const char sqlite3_version[] = "3.50.4";
const char *sqlite3_libversion(void) { return sqlite3_version; }
int puts(const char *s);
int main(void) {
    puts(sqlite3_libversion());
    return 0;
}
