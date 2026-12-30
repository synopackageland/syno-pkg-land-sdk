// DSM's native directory search bridge: a bounded, case-insensitive substring
// search of account or group names, run as the package account. DSM's own
// search returns at most the requested number of names and the total number
// of matches; it was observed answering from DSM's account database without
// listing a whole domain. Every returned name is then confirmed through NSS
// and, for domain accounts, winbind. No passwords or SDK structs cross the
// channel.
//
// ABI measured on DSM 7.4 (x86_64) and DSM 7.3.1 (armv7):
//   int search(int source, int zero, int offset, int limit, const char *query,
//              int one, int (*each)(void *entry, int index, void *ctx), void *ctx)
// source is one of 1 (local), 2 (domain) or 8 (LDAP); the result is the total
// number of matches, or negative on failure; limit 0 only counts. Only the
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

struct entry { char name[MAX_NAME]; int source; };
struct collect { struct entry *entries; int count, room, source, overflow; };

static char line_buffer[1 << 20];

static int each(void *item, int index, void *ctx) {
    (void)index;
    struct collect *c = ctx;
    const char *name = item ? *(const char **)item : NULL;
    if (c->count >= c->room || !name || !name[0] || strlen(name) >= MAX_NAME) { c->overflow = 1; return 0; }
    strcpy(c->entries[c->count].name, name);
    c->entries[c->count].source = c->source;
    c->count++;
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

static int parse_sources(const char *text) {
    int mask = 0;
    char copy[64];
    if (strlen(text) >= sizeof copy) return 0;
    strcpy(copy, text);
    for (char *save = NULL, *part = strtok_r(copy, ",", &save); part; part = strtok_r(NULL, ",", &save)) {
        int bit = !strcmp(part, "local") ? SOURCE_LOCAL : !strcmp(part, "domain") ? SOURCE_DOMAIN : !strcmp(part, "ldap") ? SOURCE_LDAP : 0;
        if (!bit || (mask & bit)) return 0;
        mask |= bit;
    }
    return mask;
}

static const char *source_name(int source) {
    return source == SOURCE_LOCAL ? "local" : source == SOURCE_DOMAIN ? "domain" : "ldap";
}

// argv: user|group, sources (comma list of local, domain, ldap), limit 1-25, query.
// Exit 2 means no trustworthy result; nothing is printed then.
int main(int argc, char **argv) {
    if (argc != 5) return 2;
    int group = !strcmp(argv[1], "group");
    if (!group && strcmp(argv[1], "user")) return 2;
    int sources = parse_sources(argv[2]);
    char *end = NULL;
    long limit = strtol(argv[3], &end, 10);
    size_t query_length = strlen(argv[4]);
    if (!sources || !end || *end || end == argv[3] || limit < 1 || limit > MAX_RESULTS ||
        query_length < 1 || query_length > MAX_QUERY || !valid_utf8((const unsigned char *)argv[4])) return 2;
    for (const unsigned char *p = (const unsigned char *)argv[4]; *p; ++p) if (*p < 32 || *p == 127) return 2;

    void *library = dlopen(DSM_SDK_LIBRARY, RTLD_NOW | RTLD_LOCAL);
    if (!library) return 2;
    search_fn search = (search_fn)dlsym(library, group ? "SLIBGroupInfoEnumBySubstr" : "SLIBUserInfoEnumBySubstr");
    check_fn expired = group ? NULL : (check_fn)dlsym(library, "SYNOUserCheckExpired");
    if (!search || (!group && !expired)) { dlclose(library); return 2; }

    static struct entry entries[MAX_RESULTS];
    struct collect c = { entries, 0, 0, 0, 0 };
    long total = 0;
    static const int order[] = { SOURCE_LOCAL, SOURCE_DOMAIN, SOURCE_LDAP };
    for (int i = 0; i < 3; i++) {
        if (!(sources & order[i])) continue;
        int before = c.count;
        c.source = order[i];
        c.room = (int)limit;
        int remaining = (int)limit - before;
        int rc = search(order[i], 0, 0, remaining, argv[4], 1, each, &c);
        if (rc < 0 || c.overflow || rc < c.count - before) { dlclose(library); return 2; }
        total += rc;
    }

    void *wb = (sources & SOURCE_DOMAIN) ? dlopen(DSM_WB_LIBRARY, RTLD_NOW | RTLD_LOCAL) : NULL;
    printf("{\"total\":%ld,\"collected\":%d,\"entries\":[", total, c.count);
    int printed = 0;
    for (int i = 0; i < c.count; i++) {
        struct entry *e = &entries[i];
        char buffer[65536], sid[256] = "";
        if (!valid_utf8((const unsigned char *)e->name)) continue;
        uint32_t id;
        const char *display = "";
        int disabled = -1;
        long members = -1;
        if (group) {
            struct group gr, *out = NULL;
            if (getgrnam_r(e->name, &gr, buffer, sizeof buffer, &out) || !out || gr.gr_gid == (gid_t)-1) continue;
            if (e->source == SOURCE_LOCAL ? strcmp(gr.gr_name, e->name) : strcasecmp(gr.gr_name, e->name)) continue;
            id = gr.gr_gid;
            long local = local_group_members(e->name, gr.gr_gid);
            if (e->source == SOURCE_LOCAL) {
                if (local < 0) continue;
                members = local;
            } else if (local != -2) {
                continue;
            }
        } else {
            struct passwd pw, *out = NULL;
            if (getpwnam_r(e->name, &pw, buffer, sizeof buffer, &out) || !out || pw.pw_uid < 1024 || pw.pw_uid == (uid_t)-1) continue;
            if (e->source == SOURCE_LOCAL ? strcmp(pw.pw_name, e->name) : strcasecmp(pw.pw_name, e->name)) continue;
            id = pw.pw_uid;
            int local = local_user(e->name, pw.pw_uid);
            if (local < 0 || local != (e->source == SOURCE_LOCAL)) continue;
            if (pw.pw_gecos && strlen(pw.pw_gecos) < MAX_NAME && valid_utf8((const unsigned char *)pw.pw_gecos)) display = pw.pw_gecos;
            // Only local accounts: a domain account's state was observed on a
            // domain controller but not on a member server, so it stays unknown.
            if (e->source == SOURCE_LOCAL) {
                int state = expired(e->name);
                disabled = state == 0 || state == 1 ? state : -1;
            }
        }
        if (e->source == SOURCE_DOMAIN && !domain_sid(wb, e->name, group, id, sid, sizeof sid)) continue;
        printf("%s{\"name\":", printed++ ? "," : "");
        json_string(e->name);
        printf(",\"id\":%lu,\"source\":\"%s\",\"display\":", (unsigned long)id, source_name(e->source));
        json_string(display);
        printf(",\"sid\":");
        if (sid[0]) json_string(sid); else printf("null");
        printf(",\"disabled\":%s", disabled < 0 ? "null" : disabled ? "true" : "false");
        if (members >= 0) printf(",\"members\":%ld}", members); else printf(",\"members\":null}");
    }
    if (wb) dlclose(wb);
    dlclose(library);
    return printf("]}\n") > 0 && !ferror(stdout) ? 0 : 2;
}
