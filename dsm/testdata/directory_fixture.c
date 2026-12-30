// Synthetic NSS, SDK and winbind boundaries; no DSM headers, libraries or source.
#define getpwnam_r fixture_getpwnam_r
#define getgrnam_r fixture_getgrnam_r
#define getgrgid_r fixture_getgrgid_r
#define dlopen fixture_dlopen
#define dlsym fixture_dlsym
#define dlclose fixture_dlclose
#define DSM_PASSWD_FILE "testdata/directory_passwd"
#define DSM_GROUP_FILE "testdata/directory_group"
#define DSM_FILE_OWNER getuid()
#include "../native/directory_check.c"

struct account { const char *name; uid_t id; gid_t gid; const char *gecos; };
static const struct account users[] = {
    {"alice", 1026, 100, "Alice Chen"}, {"bob", 1027, 1001, ""}, {"carol", 1028, 1001, "Carol"},
    {"wang", 1029, 100, "\xe7\x8e\x8b\xe5\xb0\x8f\xe6\x98\x8e"}, {"xu", 1031, 100, "Xu Alice"}, {"oddexp", 1032, 100, "Odd"},
    {"pkgsvc", 1040, 1040, "Alice Service"}, {"mallory", 1030, 100, "Not local"}, {"qq", 1050, 1050, ""},
    {"EXAMPLE\\dave", 2969567732U, 2969567745U, "Dave Example"}, {"EXAMPLE\\ghost", 2969567733U, 2969567745U, "Ghost"},
    {"EXAMPLE\\plain", 2969567734U, 2969567745U, "plain"}, {"erin", 50001, 50000, "Erin"},
};
static const struct account groups[] = { {"users", 100, 0, ""}, {"staff", 1001, 0, ""}, {"EXAMPLE\\team", 2969567800U, 0, ""} };

int fixture_getpwnam_r(const char *name, struct passwd *pw, char *buffer, size_t size, struct passwd **result) {
    (void)buffer; (void)size;
    *result = NULL;
    if (!strcmp(name, "EXAMPLE\\unreachable")) return EIO;
    for (size_t i = 0; i < sizeof users / sizeof *users; i++) {
        if (strcasecmp(users[i].name, name)) continue;
        pw->pw_name = (char *)users[i].name; pw->pw_uid = users[i].id; pw->pw_gid = users[i].gid;
        pw->pw_gecos = (char *)users[i].gecos; pw->pw_dir = "/"; pw->pw_shell = "/sbin/nologin";
        *result = pw;
    }
    return 0;
}

int fixture_getgrnam_r(const char *name, struct group *gr, char *buffer, size_t size, struct group **result) {
    (void)buffer; (void)size;
    static char *none[] = { NULL };
    *result = NULL;
    for (size_t i = 0; i < sizeof groups / sizeof *groups; i++) {
        if (strcasecmp(groups[i].name, name)) continue;
        gr->gr_name = (char *)groups[i].name; gr->gr_gid = groups[i].id; gr->gr_mem = none;
        *result = gr;
    }
    return 0;
}

// DSM's lists: its own accounts only (no package account), in DSM's order.
static char long_name[700];
// "qq": 100 names that start with it come first in DSM's order, then the
// account named exactly "qq".
static char decoys[100][16];
static const char *local_users[8 + 100 + 1] = {"alice", "bob", "carol", "wang", "xu", "mallory", "oddexp", long_name};
static const char *domain_users[] = {"EXAMPLE\\dave", "EXAMPLE\\ghost", "EXAMPLE\\plain"}, *ldap_users[] = {"erin"};
static const char *local_groups[] = {"staff", "users"}, *domain_groups[] = {"EXAMPLE\\team"};

int fixture_getgrgid_r(gid_t gid, struct group *gr, char *buffer, size_t size, struct group **result) {
    (void)buffer; (void)size;
    static char *none[] = { NULL };
    *result = NULL;
    for (size_t i = 0; i < sizeof groups / sizeof *groups; i++) {
        if (groups[i].id != gid) continue;
        gr->gr_name = (char *)groups[i].name; gr->gr_gid = groups[i].id; gr->gr_mem = none;
        *result = gr;
    }
    return 0;
}

struct item { const char *name; };
static int search(int source, int zero, int offset, int limit, const char *query, int one, each_fn fn, void *ctx, int group) {
    if (zero != 0 || one != 1 || offset != 0 || limit < 0 || !strcmp(query, "fail")) return -1;
    if (!long_name[0]) {
        memset(long_name, 'l', sizeof long_name - 1); memcpy(long_name, "long", 4);
        for (int i = 0; i < 100; i++) { snprintf(decoys[i], sizeof decoys[i], "qq%03d", i); local_users[8 + i] = decoys[i]; }
        local_users[108] = "qq";
    }
    const char **names; size_t count;
#define LIST(a) (names = a, count = sizeof a / sizeof *a)
    if (source == 1) group ? LIST(local_groups) : LIST(local_users);
    else if (source == 2) group ? LIST(domain_groups) : LIST(domain_users);
    else if (source == 8 && !group) LIST(ldap_users);
    else if (source == 8) return 0;
    else return -1;
    int total = 0;
    if (!strcmp(query, "flood")) {
        for (int i = 0; i <= limit; i++) { struct item it = { names[(size_t)i % count] }; fn(&it, i, ctx); }
        return limit + 1;
    }
    for (size_t i = 0; i < count; i++) {
        if (!strcasestr(names[i], query)) continue;
        struct item it = { names[i] };
        if (total < limit) fn(&it, total, ctx);
        total++;
    }
    return total;
}
static int user_search(int a, int b, int c, int d, const char *e, int f, each_fn g, void *h) { return search(a, b, c, d, e, f, g, h, 0); }
static int group_search(int a, int b, int c, int d, const char *e, int f, each_fn g, void *h) { return search(a, b, c, d, e, f, g, h, 1); }
static int expired_check(const char *name) { return !strcmp(name, "carol") ? 1 : !strcmp(name, "oddexp") ? -1 : 0; }

static int wb_lookup(const char *domain, const char *name, struct wb_sid *sid, int *type) {
    if (strcmp(domain, "EXAMPLE")) return 1;
    memset(sid, 0, sizeof *sid);
    sid->rev = 1; sid->count = 5; sid->auth[5] = 5;
    sid->sub[0] = 21; sid->sub[1] = 1; sid->sub[2] = 2; sid->sub[3] = 3;
    if (!strcmp(name, "dave")) { sid->sub[4] = 1145; *type = 1; return 0; }
    if (!strcmp(name, "plain")) { sid->sub[4] = 1146; *type = 1; return 0; }
    if (!strcmp(name, "team")) { sid->sub[4] = 1147; *type = 2; return 0; }
    return 1;
}
static int wb_uid(const struct wb_sid *sid, uint32_t *id) {
    if (sid->sub[4] == 1145) { *id = 2969567732U; return 0; }
    if (sid->sub[4] == 1146) { *id = 2969567734U; return 0; }
    return 1;
}
static int wb_gid(const struct wb_sid *sid, uint32_t *id) {
    if (sid->sub[4] == 1147) { *id = 2969567800U; return 0; }
    return 1;
}
static int wb_string(const struct wb_sid *sid, char *buffer, int size) {
    return snprintf(buffer, (size_t)size, "S-1-5-21-1-2-3-%u", sid->sub[4]);
}

void *fixture_dlopen(const char *path, int flags) { (void)path; (void)flags; return (void *)1; }
int fixture_dlclose(void *handle) { (void)handle; return 0; }
void *fixture_dlsym(void *handle, const char *name) {
    (void)handle;
    if (!strcmp(name, "SLIBUserInfoEnumBySubstr")) return (void *)user_search;
    if (!strcmp(name, "SLIBGroupInfoEnumBySubstr")) return (void *)group_search;
    if (!strcmp(name, "SYNOUserCheckExpired")) return (void *)expired_check;
    if (!strcmp(name, "wbcLookupName")) return (void *)wb_lookup;
    if (!strcmp(name, "wbcSidToUid")) return (void *)wb_uid;
    if (!strcmp(name, "wbcSidToGid")) return (void *)wb_gid;
    if (!strcmp(name, "wbcSidToStringBuf")) return (void *)wb_string;
    return NULL;
}
