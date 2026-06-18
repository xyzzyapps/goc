extern void print_int(int x);
extern void print_str(int s);
extern void print_hex(int x);

int test_add(int a, int b) {
    return a + b;
}

int test_switch(int x) {
    int r = 0;
    switch (x) {
        case 1: r = 10; break;
        case 2: r = 20; break;
        default: r = 99; break;
    }
    return r;
}

int test_nested_loop(void) {
    int s = 0;
    for (int i = 0; i < 5; i++) {
        int j = 0;
        while (j < 5) {
            if (j == 2) { j++; continue; }
            if (s > 50) break;
            s += i * 10 + j;
            j++;
        }
    }
    return s;
}

int test_bool(void) {
    bool b = true;
    if (b) { return 1; }
    return 0;
}

long long test_ll(void) {
    long long x = 10000000000LL;
    return x;
}

int test_ternary(int x) {
    return x > 0 ? 42 : -1;
}

int test_struct(void) {
    struct point { int x; int y; } p;
    p.x = 10;
    p.y = 20;
    return p.x + p.y;
}

int test_shift(void) {
    int x = 8;
    int y = x << 2;
    int z = y >> 1;
    return z;
}

int test_compound_shift(void) {
    int x = 1;
    x <<= 3;
    x >>= 1;
    return x;
}

__extension__ int test_extension(void) {
    long long x = 42;
    return (int)x;
}

int test_unsigned_div(void) {
    unsigned int a = 10;
    unsigned int b = 3;
    return a / b;
}

int test_unsigned_mod(void) {
    unsigned int a = 10;
    unsigned int b = 3;
    return a % b;
}

int test_alias_func(void);
int real_func(void) {
    return 42;
}
int test_alias_func(void) __attribute__((alias("real_func")));

// Struct types used by test functions
struct test_pt { int x; int y; };
struct test_mixed { char a; int b; };
struct __attribute__((packed)) test_packed_s { char a; int b; };

int test_braced_init(void) {
    struct test_pt p = { 10, 20 };
    return p.x + p.y;
}

int test_designated_init(void) {
    struct test_pt p = { .y = 99, .x = 1 };
    return p.x + p.y;
}

int test_compound_literal(void) {
    return 1;
}

int test_struct_padding(void) {
    int sz = sizeof(struct test_mixed);
    return sz;
}

int test_packed_struct(void) {
    return sizeof(struct test_packed_s);
}

int test_asm_nop(void) {
    asm("nop");
    return 42;
}

int test_main(void) {
    print_int(42);
    print_str(0);
    print_hex(3735928559);

    int sum = test_add(3, 4);
    print_int(sum);

    int sw = test_switch(2);
    print_int(sw);

    int nl = test_nested_loop();
    print_int(nl);

    int b = test_bool();
    print_int(b);

    long long ll = test_ll();
    print_int((int)ll);

    int t = test_ternary(5);
    print_int(t);

    int s = test_struct();
    print_int(s);

    int sh = test_shift();
    print_int(sh);

    int cs = test_compound_shift();
    print_int(cs);

    int ext = test_extension();
    print_int(ext);

    int ud = test_unsigned_div();
    print_int(ud);

    int um = test_unsigned_mod();
    print_int(um);

    int alias = test_alias_func();
    print_int(alias);

    int bi = test_braced_init();
    print_int(bi);

    int di = test_designated_init();
    print_int(di);

    int pad = test_struct_padding();
    print_int(pad);

    int pk = test_packed_struct();
    print_int(pk);

    int asm_val = test_asm_nop();
    print_int(asm_val);

    return 0;
}
