int putchar(int c);

double add(double a, double b) {
    return a + b;
}

int main(void) {
    double x = add(1.5, 2.25);
    if (x > 3.0) {
        putchar('O');
        putchar('K');
        putchar('\n');
        return 0;
    }
    return 1;
}
