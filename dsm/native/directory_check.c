// DSM's native directory search bridge: a bounded, case-insensitive substring
// search of account or group names, run as the package account. DSM's own
// search returns at most the requested number of names and the total number
// of matches; it was observed answering from DSM's account database without
// listing a whole domain. Every returned name is then confirmed through NSS
// and, for domain accounts, winbind. No passwords or SDK structs cross the
// channel.
//
// One run searches one source, looks up one exact name, or names a list of
// group ids. For local accounts it also matches the full
// name in the root-owned local passwd file, limited to the accounts DSM's own
// list contains; DSM's search itself matches names only.
//
// ABI measured on DSM 7.4 (x86_64) and DSM 7.3.1 (armv7):
//   int search(int source, int zero, int offset, int limit, const char *query,
//              int one, int (*each)(void *entry, int index, void *ctx), void *ctx)
// source is one of 1 (local), 2 (domain) or 8 (LDAP); the result is the total
// number of matches, or negative on failure; limit 0 only counts; an empty
// query matches every name. Only the
// first member of an entry, its name pointer, is read: the rest of the layout
// differs between 32-bit and 64-bit builds.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <grp.h>
#include <pwd.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <sys/stat.h>
#include <unistd.h>
#ifndef DSM_SDK_LIBRARY
#define DSM_SDK_LIBRARY "/usr/lib/libsynosdk.so"
#endif
#ifndef DSM_WB_LIBRARY
#define DSM_WB_LIBRARY "/var/packages/SMBService/target/usr/lib/libwbclient.so.0"
#endif
#ifndef DSM_PASSWD_FILE
#define DSM_PASSWD_FILE "/etc/passwd"
#endif
#ifndef DSM_GROUP_FILE
#define DSM_GROUP_FILE "/etc/group"
#endif
#ifndef DSM_FILE_OWNER
#define DSM_FILE_OWNER 0
#endif

#define MAX_RESULTS 25
#define MAX_NAME 512
#define MAX_QUERY 64
#define MAX_LOCAL_MEMBERS 4096
#define MAX_LOCAL_ACCOUNTS 4096
// DSM is asked for at most this many names per search, so that exact and
// leading matches can come first; at most MAX_RESULTS are returned.
#define MAX_WINDOW 200
#define SOURCE_LOCAL 1
#define SOURCE_DOMAIN 2
#define SOURCE_LDAP 8

typedef int (*each_fn)(void *, int, void *);
typedef int (*search_fn)(int, int, int, int, const char *, int, each_fn, void *);
typedef int (*check_fn)(const char *);

// libwbclient's public SID type and calls.
struct wb_sid { uint8_t rev; uint8_t count; uint8_t auth[6]; uint32_t sub[15]; };
typedef int (*wb_lookup_fn)(const char *, const char *, struct wb_sid *, int *);
typedef int (*wb_to_id_fn)(const struct wb_sid *, uint32_t *);
typedef int (*wb_string_fn)(const struct wb_sid *, char *, int);

struct entry { char name[MAX_NAME]; int source; int rank; int order; };
struct collect { struct entry *entries; int count, room, source, overflow; };

static char line_buffer[1 << 20];

// Copies each name DSM returns. A name too long to copy keeps its place as an
// empty entry: it is left out later and counted as omitted.
static int each(void *item, int index, void *ctx) {
    (void)index;
    struct collect *c = ctx;
    const char *name = item ? *(const char **)item : NULL;
    if (c->count >= c->room) { c->overflow = 1; return 0; }
    struct entry *e = &c->entries[c->count++];
    e->source = c->source;
    e->name[0] = '\0';
    if (name && name[0] && strlen(name) < MAX_NAME) strcpy(e->name, name);
    return 0;
}

static int valid_utf8(const unsigned char *s) {
    while (*s) {
        if (*s < 0x80) { s++; continue; }
        int n = (*s & 0xE0) == 0xC0 ? 1 : (*s & 0xF0) == 0xE0 ? 2 : (*s & 0xF8) == 0xF0 ? 3 : -1;
        if (n < 0 || (n == 1 && *s < 0xC2) || (*s == 0xF4 && (s[1] & 0xF0) != 0x80) || *s > 0xF4) return 0;
        if (*s == 0xE0 && s[1] < 0xA0) return 0;
        if (*s == 0xED && s[1] > 0x9F) return 0;
        if (*s == 0xF0 && s[1] < 0x90) return 0;
        for (int i = 1; i <= n; i++) if ((s[i] & 0xC0) != 0x80) return 0;
        s += n + 1;
    }
    return 1;
}

static void json_string(const char *s) {
    putchar('"');
    for (const unsigned char *p = (const unsigned char *)s; *p; ++p) {
        if (*p == '"' || *p == '\\') { putchar('\\'); putchar(*p); }
        else if (*p < 32 || *p == 127) printf("\\u%04x", *p);
        else putchar(*p);
    }
    putchar('"');
}

static FILE *open_local(const char *path) {
    FILE *file = fopen(path, "re");
    struct stat st;
    if (!file) return NULL;
    if (fstat(fileno(file), &st) || !S_ISREG(st.st_mode) || st.st_uid != (uid_t)(DSM_FILE_OWNER) || (st.st_mode & 022)) {
        fclose(file);
        return NULL;
    }
    return file;
}

// 1 when the root-owned local passwd file has exactly this name and uid,
// 0 when it lacks the name, -1 when it cannot be read or disagrees.
static int local_user(const char *name, uid_t uid) {
    FILE *file = open_local(DSM_PASSWD_FILE);
    if (!file) return -1;
    struct passwd entry, *out = NULL;
    int found = 0, rc;
    while ((rc = fgetpwent_r(file, &entry, line_buffer, sizeof line_buffer, &out)) == 0 && out) {
        if (!strcmp(entry.pw_name, name)) {
            if (found || entry.pw_uid != uid) { fclose(file); return -1; }
            found = 1;
        }
    }
    fclose(file);
    return rc == ENOENT ? found : -1;
}

// The local group's member count: listed members plus accounts whose primary
// group it is, each counted once. -1 when unknown; -2 when not a local group.
static long local_group_members(const char *name, gid_t gid) {
    static char *members[MAX_LOCAL_MEMBERS];
    static char names[1 << 20];
    FILE *file = open_local(DSM_GROUP_FILE);
    if (!file) return -1;
    struct group entry, *out = NULL;
    int found = 0, rc, count = 0;
    size_t used = 0;
    while ((rc = fgetgrent_r(file, &entry, line_buffer, sizeof line_buffer, &out)) == 0 && out) {
        if (strcmp(entry.gr_name, name)) continue;
        if (found || entry.gr_gid != gid) { fclose(file); return -1; }
        found = 1;
        for (char **m = entry.gr_mem; m && *m; ++m) {
            size_t length = strlen(*m) + 1;
            if (count >= MAX_LOCAL_MEMBERS || length > sizeof names - used) { fclose(file); return -1; }
            int duplicate = 0;
            for (int i = 0; i < count && !duplicate; i++) duplicate = !strcmp(members[i], *m);
            if (duplicate) continue;
            members[count++] = memcpy(names + used, *m, length);
            used += length;
        }
    }
    fclose(file);
    if (rc != ENOENT) return -1;
    if (!found) return -2;
    long total = count;
    file = open_local(DSM_PASSWD_FILE);
    if (!file) return -1;
    struct passwd account, *pw = NULL;
    while ((rc = fgetpwent_r(file, &account, line_buffer, sizeof line_buffer, &pw)) == 0 && pw) {
        if (account.pw_gid != gid) continue;
        int listed = 0;
        for (int i = 0; i < count && !listed; i++) listed = !strcmp(members[i], account.pw_name);
        if (!listed) total++;
    }
    fclose(file);
    return rc == ENOENT ? total : -1;
}

// Binds a domain name to its SID through winbind: the name must resolve to a
// SID of the expected kind that maps back to the same id. 1 on success.
static int domain_sid(void *wb, const char *name, int group, uint32_t id, char *sid, int size) {
    if (!wb) return 0;
    wb_lookup_fn lookup = (wb_lookup_fn)dlsym(wb, "wbcLookupName");
    wb_to_id_fn to_id = (wb_to_id_fn)dlsym(wb, group ? "wbcSidToGid" : "wbcSidToUid");
    wb_string_fn string = (wb_string_fn)dlsym(wb, "wbcSidToStringBuf");
    const char *separator = strchr(name, '\\');
    if (!lookup || !to_id || !string || !separator || separator == name || separator - name > 255 || !separator[1]) return 0;
    char domain[256];
    memcpy(domain, name, (size_t)(separator - name));
    domain[separator - name] = '\0';
    struct wb_sid value;
    int type = 0;
    uint32_t mapped = 0;
    // 1 is a user; 2 a domain group and 4 a domain-local group (alias).
    if (lookup(domain, separator + 1, &value, &type) != 0 || (group ? type != 2 && type != 4 : type != 1)) return 0;
    if (to_id(&value, &mapped) != 0 || mapped != id) return 0;
    int length = string(&value, sid, size);
    return length > 0 && length < size && !strncmp(sid, "S-1-", 4);
}

static int parse_source(const char *text) {
    return !strcmp(text, "local") ? SOURCE_LOCAL : !strcmp(text, "domain") ? SOURCE_DOMAIN : !strcmp(text, "ldap") ? SOURCE_LDAP : 0;
}

static const char *source_name(int source) {
    return source == SOURCE_LOCAL ? "local" : source == SOURCE_DOMAIN ? "domain" : "ldap";
}

// How well a name matches: 0 the whole name (or, for DOMAIN\name, the part
// after the domain), 1 the whole full name, 2 the start of the name, 3 the
// start of the full name, 4 anywhere. ASCII letters compare without case.
static int rank_of(const char *name, const char *display, const char *query) {
    size_t n = strlen(query);
    const char *separator = strchr(name, '\\');
    const char *bare = separator ? separator + 1 : name;
    if (!strcasecmp(name, query) || !strcasecmp(bare, query)) return 0;
    if (display && display[0] && !strcasecmp(display, query)) return 1;
    if (!strncasecmp(name, query, n) || !strncasecmp(bare, query, n)) return 2;
    if (display && display[0] && !strncasecmp(display, query, n)) return 3;
    return 4;
}

// Stable: equal ranks keep DSM's order.
static void sort_by_rank(struct entry *entries, int count) {
    for (int i = 1; i < count; i++) {
        struct entry moving = entries[i];
        int j = i - 1;
        while (j >= 0 && (entries[j].rank > moving.rank || (entries[j].rank == moving.rank && entries[j].order > moving.order))) {
            entries[j + 1] = entries[j];
            j--;
        }
        entries[j + 1] = moving;
    }
}

// Local accounts whose full name contains query but whose name does not, among
// the accounts in DSM's own list (which leaves out package service accounts).
// It also ranks DSM's name matches by full name. Full name matches are kept
// while the window has room; a whole full-name match always is. Returns how
// many full name matches there are, or -1 when they could not be searched.
static long local_display_matches(search_fn search, const char *query, struct collect *c, int name_matches) {
    static struct entry known[MAX_LOCAL_ACCOUNTS];
    struct collect all = { known, 0, MAX_LOCAL_ACCOUNTS, SOURCE_LOCAL, 0 };
    int listed = search(SOURCE_LOCAL, 0, 0, MAX_LOCAL_ACCOUNTS, "", 1, each, &all);
    if (listed < 0 || listed > MAX_LOCAL_ACCOUNTS || all.overflow || listed != all.count) return -1;
    FILE *file = open_local(DSM_PASSWD_FILE);
    if (!file) return -1;
    struct passwd account, *pw = NULL;
    long found = 0;
    int rc;
    while ((rc = fgetpwent_r(file, &account, line_buffer, sizeof line_buffer, &pw)) == 0 && pw) {
        const char *gecos = account.pw_gecos ? account.pw_gecos : "";
        int named = -1;
        for (int i = 0; i < name_matches && named < 0; i++) if (!strcmp(c->entries[i].name, account.pw_name)) named = i;
        if (named >= 0) { c->entries[named].rank = rank_of(account.pw_name, gecos, query); continue; }
        // ASCII letters compare without case; other bytes must match exactly.
        if (!gecos[0] || !strcasestr(gecos, query) || strcasestr(account.pw_name, query)) continue;
        int dsm = 0;
        for (int i = 0; i < all.count && !dsm; i++) dsm = !strcmp(known[i].name, account.pw_name);
        if (!dsm || strlen(account.pw_name) >= MAX_NAME) continue;
        found++;
        int rank = rank_of(account.pw_name, gecos, query);
        if (c->count < MAX_WINDOW || (rank == 1 && c->count < MAX_WINDOW + MAX_RESULTS)) {
            struct entry *e = &c->entries[c->count];
            strcpy(e->name, account.pw_name);
            e->source = SOURCE_LOCAL;
            e->rank = rank;
            e->order = c->count++;
        }
    }
    fclose(file);
    return rc == ENOENT ? found : -1;
}

// Whether name is in DSM's own list of one source (local lists leave out
// package service accounts and groups).
static int dsm_lists(search_fn search, int source, const char *name) {
    static struct entry found[MAX_WINDOW];
    struct collect c = { found, 0, MAX_WINDOW, source, 0 };
    int rc = search(source, 0, 0, MAX_WINDOW, name, 1, each, &c);
    if (rc < 0 || c.overflow) return -1;
    for (int i = 0; i < c.count; i++) if (!strcmp(found[i].name, name)) return 1;
    return 0;
}

struct confirmed { uint32_t id; char display[MAX_NAME]; char sid[256]; int disabled; long members; };

// Confirms one name from one source through NSS, the root-owned local files,
// DSM's expiry check and winbind. 1 when confirmed, 0 when not, -1 when NSS
// itself failed (as opposed to reporting no such name).
static int confirm(const char *name, int group, int source, void *wb, check_fn expired, struct confirmed *out) {
    char buffer[65536];
    memset(out, 0, sizeof *out);
    out->disabled = -1;
    out->members = -1;
    if (!name[0] || !valid_utf8((const unsigned char *)name)) return 0;
    if (group) {
        struct group gr, *found = NULL;
        int rc = getgrnam_r(name, &gr, buffer, sizeof buffer, &found);
        if (rc && rc != ENOENT && rc != ESRCH) return -1;
        if (!found || gr.gr_gid == (gid_t)-1) return 0;
        if (source == SOURCE_LOCAL ? strcmp(gr.gr_name, name) : strcasecmp(gr.gr_name, name)) return 0;
        out->id = gr.gr_gid;
        long local = local_group_members(name, gr.gr_gid);
        if (source == SOURCE_LOCAL) {
            if (local < 0) return 0;
            out->members = local;
        } else if (local != -2) {
            return 0;
        }
    } else {
        struct passwd pw, *found = NULL;
        int rc = getpwnam_r(name, &pw, buffer, sizeof buffer, &found);
        if (rc && rc != ENOENT && rc != ESRCH) return -1;
        if (!found || pw.pw_uid < 1024 || pw.pw_uid == (uid_t)-1) return 0;
        if (source == SOURCE_LOCAL ? strcmp(pw.pw_name, name) : strcasecmp(pw.pw_name, name)) return 0;
        out->id = pw.pw_uid;
        int local = local_user(name, pw.pw_uid);
        if (local < 0 || local != (source == SOURCE_LOCAL)) return 0;
        if (pw.pw_gecos && strlen(pw.pw_gecos) < MAX_NAME && valid_utf8((const unsigned char *)pw.pw_gecos)) strcpy(out->display, pw.pw_gecos);
        // Only local accounts: a domain account's state was observed on a
        // domain controller but not on a member server, so it stays unknown.
        // A failed check is unknown too.
        if (source == SOURCE_LOCAL) {
            int state = expired(name);
            out->disabled = state == 0 || state == 1 ? state : -1;
        }
    }
    if (source == SOURCE_DOMAIN && !domain_sid(wb, name, group, out->id, out->sid, sizeof out->sid)) return 0;
    return 1;
}

static void print_entry(int *printed, const char *name, int source, const struct confirmed *c) {
    printf("%s{\"name\":", (*printed)++ ? "," : "");
    json_string(name);
    printf(",\"id\":%lu,\"source\":\"%s\",\"display\":", (unsigned long)c->id, source_name(source));
    json_string(c->display);
    printf(",\"sid\":");
    if (c->sid[0]) json_string(c->sid); else printf("null");
    printf(",\"disabled\":%s", c->disabled < 0 ? "null" : c->disabled ? "true" : "false");
    if (c->members >= 0) printf(",\"members\":%ld}", c->members); else printf(",\"members\":null}");
}

static int finish(void *library, void *wb) {
    if (wb) dlclose(wb);
    if (library) dlclose(library);
    return printf("]}\n") > 0 && !ferror(stdout) ? 0 : 2;
}

// gids <gid>...: names a caller's groups. Each is local (in the root-owned
// group file) or a domain group bound to its SID through winbind; any other
// group, including LDAP, is left out.
static int name_groups(int argc, char **argv) {
    if (argc < 3 || argc > 2 + 1024) return 2;
    static gid_t gids[1024];
    for (int i = 2; i < argc; i++) {
        char *end = NULL;
        unsigned long value = strtoul(argv[i], &end, 10);
        if (!end || *end || end == argv[i] || argv[i][0] == '-' || value >= 0xFFFFFFFFUL) return 2;
        gids[i - 2] = (gid_t)value;
    }
    void *wb = dlopen(DSM_WB_LIBRARY, RTLD_NOW | RTLD_LOCAL);
    int count = argc - 2, printed = 0;
    printf("{\"total\":%d,\"collected\":%d,\"display_names\":false,\"entries\":[", count, count);
    for (int i = 0; i < count; i++) {
        char buffer[65536], name[MAX_NAME];
        struct group gr, *found = NULL;
        if (getgrgid_r(gids[i], &gr, buffer, sizeof buffer, &found) || !found || strlen(gr.gr_name) >= MAX_NAME) continue;
        strcpy(name, gr.gr_name);
        long local = local_group_members(name, gids[i]);
        int source = local >= 0 ? SOURCE_LOCAL : local == -2 && strchr(name, '\\') ? SOURCE_DOMAIN : 0;
        struct confirmed c;
        if (!source || confirm(name, 1, source, wb, NULL, &c) != 1 || c.id != gids[i]) continue;
        print_entry(&printed, name, source, &c);
    }
    return finish(NULL, wb);
}

// argv: user|group, source (local, domain or ldap), limit 1-25, query: a search.
// argv: user|group, source, exact, name: one exact name (total 1 when found).
// argv: gids, gid...: see name_groups.
// Exit 2 means no trustworthy result; nothing is printed then.
int main(int argc, char **argv) {
    if (argc >= 2 && !strcmp(argv[1], "gids")) return name_groups(argc, argv);
    if (argc != 5) return 2;
    int group = !strcmp(argv[1], "group");
    if (!group && strcmp(argv[1], "user")) return 2;
    int source = parse_source(argv[2]);
    int exact = !strcmp(argv[3], "exact");
    char *end = NULL;
    long limit = exact ? 1 : strtol(argv[3], &end, 10);
    size_t query_length = strlen(argv[4]);
    if (!source || (!exact && (!end || *end || end == argv[3])) || limit < 1 || limit > MAX_RESULTS ||
        query_length < 1 || query_length > (exact ? MAX_NAME - 1 : MAX_QUERY) || !valid_utf8((const unsigned char *)argv[4])) return 2;
    for (const unsigned char *p = (const unsigned char *)argv[4]; *p; ++p) if (*p < 32 || *p == 127) return 2;

    void *library = dlopen(DSM_SDK_LIBRARY, RTLD_NOW | RTLD_LOCAL);
    if (!library) return 2;
    search_fn search = (search_fn)dlsym(library, group ? "SLIBGroupInfoEnumBySubstr" : "SLIBUserInfoEnumBySubstr");
    check_fn expired = group ? NULL : (check_fn)dlsym(library, "SYNOUserCheckExpired");
    if (!search || (!group && !expired)) { dlclose(library); return 2; }
    void *wb = source == SOURCE_DOMAIN ? dlopen(DSM_WB_LIBRARY, RTLD_NOW | RTLD_LOCAL) : NULL;

    if (exact) {
        struct confirmed c;
        int listed = source == SOURCE_LOCAL ? dsm_lists(search, source, argv[4]) : 1;
        int found = listed < 0 ? -1 : listed ? confirm(argv[4], group, source, wb, expired, &c) : 0;
        if (found < 0) { if (wb) dlclose(wb); dlclose(library); return 2; }
        int printed = 0;
        printf("{\"total\":%d,\"collected\":%d,\"display_names\":false,\"entries\":[", found, found);
        if (found) print_entry(&printed, argv[4], source, &c);
        return finish(library, wb);
    }

    static struct entry entries[MAX_WINDOW + MAX_RESULTS];
    struct collect c = { entries, 0, MAX_WINDOW, source, 0 };
    int rc = search(source, 0, 0, MAX_WINDOW, argv[4], 1, each, &c);
    if (rc < 0 || c.overflow || rc < c.count) { if (wb) dlclose(wb); dlclose(library); return 2; }
    for (int i = 0; i < c.count; i++) { entries[i].rank = rank_of(entries[i].name, "", argv[4]); entries[i].order = i; }
    long total = rc;
    int display_names = 0;
    if (!group && source == SOURCE_LOCAL) {
        long more = local_display_matches(search, argv[4], &c, c.count);
        if (more >= 0) { total += more; display_names = 1; }
    }
    sort_by_rank(entries, c.count);
    // Confirm in rank order until limit entries are confirmed; every name
    // looked at counts as collected, confirmed or not.
    int printed = 0, collected = 0;
    struct confirmed confirmed[MAX_RESULTS];
    int picked[MAX_RESULTS];
    for (int i = 0; i < c.count && printed < limit; i++) {
        collected++;
        if (confirm(entries[i].name, group, source, wb, expired, &confirmed[printed]) == 1) picked[printed++] = i;
    }
    printf("{\"total\":%ld,\"collected\":%d,\"display_names\":%s,\"entries\":[", total, collected, display_names ? "true" : "false");
    int shown = 0;
    for (int i = 0; i < printed; i++) print_entry(&shown, entries[picked[i]].name, source, &confirmed[i]);
    return finish(library, wb);
}
