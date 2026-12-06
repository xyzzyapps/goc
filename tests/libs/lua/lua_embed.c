/* Embedded Lua VM execution test (closures, tables, arithmetic, C->Lua->C callback). */
#include <stdio.h>
#include <stddef.h>

typedef struct lua_State lua_State;
typedef int (*lua_CFunction)(lua_State *L);

extern lua_State *luaL_newstate(void);
extern void lua_close(lua_State *L);
extern int luaL_loadstring(lua_State *L, const char *s);
#ifdef GOCC_LUA51
extern int lua_pcall(lua_State *L, int nargs, int nresults, int errfunc);
extern long long lua_tointeger(lua_State *L, int idx);
#else
extern int lua_pcallk(lua_State *L, int nargs, int nresults, int errfunc, long long ctx, void *k);
extern long long lua_tointegerx(lua_State *L, int idx, int *isnum);
#endif
extern void lua_pushcclosure(lua_State *L, lua_CFunction fn, int n);
extern void lua_setglobal(lua_State *L, const char *name);
extern void lua_pushinteger(lua_State *L, long long n);

static int c_triple(lua_State *L) {
#ifdef GOCC_LUA51
    long long v = lua_tointeger(L, 1);
#else
    long long v = lua_tointegerx(L, 1, NULL);
#endif
    lua_pushinteger(L, v * 3);
    return 1;
}

int main(void) {
    lua_State *L = luaL_newstate();
    if (!L) { printf("FAIL: luaL_newstate\n"); return 1; }

    /* Register gocc-compiled C function inside Lua VM! */
    lua_pushcclosure(L, c_triple, 0);
    lua_setglobal(L, "c_triple");

    const char *script =
        "local function fib(n) if n <= 1 then return n end return fib(n-1) + fib(n-2) end\n"
        "local t = { a = 10, b = fib(10) }\n"
        "return c_triple(t.a + t.b)\n"; /* c_triple(10 + 55) = 195 */

    if (luaL_loadstring(L, script) != 0) {
        printf("FAIL: luaL_loadstring\n");
        lua_close(L);
        return 2;
    }
#ifdef GOCC_LUA51
    int rc = lua_pcall(L, 0, 1, 0);
    long long res = lua_tointeger(L, -1);
#else
    int rc = lua_pcallk(L, 0, 1, 0, 0, NULL);
    long long res = lua_tointegerx(L, -1, NULL);
#endif
    lua_close(L);

    if (rc != 0 || res != 195) {
        printf("FAIL: lua rc=%d res=%lld want 195\n", rc, res);
        return 3;
    }
    printf("lua_embed: PASS\n");
    return 0;
}
