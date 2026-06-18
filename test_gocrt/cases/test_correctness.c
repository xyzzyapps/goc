extern void print_int(int x);

int fact(int n) {
    if (n <= 1) {
        return 1;
    }
    return n * fact(n - 1);
}

int test_char_array(void) {
    char a[4];
    a[0] = 1;
    a[1] = 2;
    a[2] = 3;
    a[3] = 4;
    return a[0] + a[1] + a[2] + a[3];
}

int test_signed_char(void) {
    signed char c = -1;
    if (c < 0) {
        return 1;
    }
    return 0;
}

int test_unsigned_char(void) {
    unsigned char c = 255;
    if (c > 200) {
        return 1;
    }
    return 0;
}

int test_main(void) {
    print_int(fact(5));
    print_int(test_char_array());
    print_int(test_signed_char());
    print_int(test_unsigned_char());
    return 0;
}
