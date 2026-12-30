// Synthetic NSS, SDK and winbind boundaries; no DSM headers, libraries or source.
#define getpwnam_r fixture_getpwnam_r
#define getgrnam_r fixture_getgrnam_r
#define dlopen fixture_dlopen
#define dlsym fixture_dlsym
#define dlclose fixture_dlclose
#define DSM_PASSWD_FILE "testdata/directory_passwd"
#define DSM_GROUP_FILE "testdata/directory_group"
#define DSM_FILE_OWNER getuid()
#include "../native/directory_check.c"

struct account { const char *name; uid_t id; gid_t gid; const char *gecos; };
static const struct account users[] = {
    {"alice", 1026, 100, "Alice Example"}, {"bob", 1027, 1001, ""}, {"carol", 1028, 1001, "Carol"},
    {"mallory", 1030, 100, "Not local"}, {"EXAMPLE\\dave", 2969567732U, 2969567745U, "Dave Example"},
    {"EXAMPLE\\ghost", 2969567733U, 2969567745U, "Ghost"}, {"EXAMPLE\\plain", 2969567734U, 2969567745U, "plain"},
    {"erin", 50001, 50000, "Erin"},
};
static const struct account groups[] = { {"users", 100, 0, ""}, {"staff", 1001, 0, ""}, {"EXAMPLE\\team", 2969567800U, 0, ""} };

int fixture_getpwnam_r(const char *name, struct passwd *pw, char *buffer, size_t size, struct passwd **result) {
    (void)buffer; (void)size;
    *result = NULL;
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

struct item { const char *name; };
static int search(int source, int zero, int offset, int limit, const char *query, int one, each_fn fn, void *ctx, int group) {
    static const char *local_users[] = {"alice", "carol", "mallory", "dana"}, *domain_users[] = {"EXAMPLE\\dave", "EXAMPLE\\ghost", "EXAMPLE\\plain"}, *ldap_users[] = {"erin"};
    static const char *local_groups[] = {"staff", "users"}, *domain_groups[] = {"EXAMPLE\\team"};
    if (zero != 0 || one != 1 || offset != 0 || limit < 0 || !strcmp(query, "fail")) return -1;
    const char **names; int count, total;
    if (source == 1) { names = group ? local_groups : local_users; count = group ? 2 : 3; total = group ? 2 : 4; }
    else if (source == 2) { names = group ? domain_groups : domain_users; count = group ? 1 : 3; total = count; }
    else if (source == 8) { names = ldap_users; count = group ? 0 : 1; total = count; }
    else return -1;
    if (!strcmp(query, "flood")) limit++;
    for (int i = 0; i < count && i < limit; i++) { struct item it = { names[i] }; fn(&it, i, ctx); }
    return total;
}
static int user_search(int a, int b, int c, int d, const char *e, int f, each_fn g, void *h) { return search(a, b, c, d, e, f, g, h, 0); }
static int group_search(int a, int b, int c, int d, const char *e, int f, each_fn g, void *h) { return search(a, b, c, d, e, f, g, h, 1); }
static int expired_check(const char *name) { return !strcmp(name, "carol"); }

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
