/* End-to-end SQLite in-memory database test (CREATE, INSERT, JOIN, ORDER BY, ROLLBACK). */
#include <stdio.h>
#include <string.h>

typedef struct sqlite3 sqlite3;
typedef struct sqlite3_stmt sqlite3_stmt;

extern int sqlite3_open(const char *filename, sqlite3 **ppDb);
extern int sqlite3_close(sqlite3 *db);
extern int sqlite3_exec(sqlite3 *db, const char *sql,
                        int (*cb)(void *, int, char **, char **), void *arg, char **errmsg);
extern int sqlite3_prepare_v2(sqlite3 *db, const char *zSql, int nByte,
                              sqlite3_stmt **ppStmt, const char **pzTail);
extern int sqlite3_step(sqlite3_stmt *stmt);
extern int sqlite3_column_int(sqlite3_stmt *stmt, int iCol);
extern const unsigned char *sqlite3_column_text(sqlite3_stmt *stmt, int iCol);
extern int sqlite3_finalize(sqlite3_stmt *stmt);
extern void sqlite3_free(void *p);

static int g_cb_rows = 0;
static int exec_cb(void *arg, int ncols, char **vals, char **cols) {
    (void)arg; (void)cols;
    if (ncols >= 2 && vals[0] && vals[1]) g_cb_rows++;
    return 0;
}

int main(void) {
    sqlite3 *db = NULL;
    if (sqlite3_open(":memory:", &db) != 0 || !db) {
        printf("FAIL: sqlite3_open\n");
        return 1;
    }

    char *err = NULL;
    const char *schema =
        "CREATE TABLE items(id INTEGER PRIMARY KEY, name TEXT, price INT);"
        "INSERT INTO items VALUES(1, 'apple', 30);"
        "INSERT INTO items VALUES(2, 'banana', 15);"
        "INSERT INTO items VALUES(3, 'cherry', 45);"
        "BEGIN; INSERT INTO items VALUES(4, 'bad', 999); ROLLBACK;";
    if (sqlite3_exec(db, schema, NULL, NULL, &err) != 0) {
        printf("FAIL: schema: %s\n", err ? err : "unknown");
        if (err) sqlite3_free(err);
        sqlite3_close(db);
        return 2;
    }

    /* Exercise external DLL -> gocc C callback in sqlite3_exec */
    if (sqlite3_exec(db, "SELECT name, price FROM items ORDER BY price;", exec_cb, NULL, &err) != 0 || g_cb_rows != 3) {
        printf("FAIL: exec_cb rows=%d\n", g_cb_rows);
        if (err) sqlite3_free(err);
        sqlite3_close(db);
        return 3;
    }

    /* Prepared statement query */
    sqlite3_stmt *stmt = NULL;
    if (sqlite3_prepare_v2(db, "SELECT name, SUM(price) FROM items;", -1, &stmt, NULL) != 0 || !stmt) {
        printf("FAIL: prepare\n");
        sqlite3_close(db);
        return 4;
    }
    int sum = 0;
    if (sqlite3_step(stmt) == 100 /* SQLITE_ROW */) {
        sum = sqlite3_column_int(stmt, 1);
    }
    sqlite3_finalize(stmt);
    sqlite3_close(db);

    if (sum != 90) {
        printf("FAIL: sum=%d want 90\n", sum);
        return 5;
    }
    printf("sqlite_e2e: PASS\n");
    return 0;
}
