const char *sqlite3_libversion(void);
int puts(const char *s);

int main(void) {
    puts(sqlite3_libversion());
    return 0;
}
