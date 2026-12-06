/* Headless GLFW3 FFI & external-DLL error callback ABI test. */
#include <stdio.h>
#include <string.h>

typedef void (*GLFWerrorfun)(int error_code, const char *description);

extern void glfwGetVersion(int *major, int *minor, int *rev);
extern const char *glfwGetVersionString(void);
extern GLFWerrorfun glfwSetErrorCallback(GLFWerrorfun callback);
extern void glfwWindowHint(int hint, int value);

static int g_err_called = 0;
static int g_err_code = 0;

static void my_glfw_error_cb(int code, const char *desc) {
    (void)desc;
    g_err_called++;
    g_err_code = code;
}

int main(void) {
    int maj = 0, min = 0, rev = 0;
    glfwGetVersion(&maj, &min, &rev);
    if (maj < 3) {
        printf("FAIL: glfwGetVersion=%d.%d.%d\n", maj, min, rev);
        return 1;
    }
    const char *vs = glfwGetVersionString();
    if (!vs || strlen(vs) == 0) {
        printf("FAIL: glfwGetVersionString empty\n");
        return 2;
    }

    /* Register callback and deliberately trigger GLFW_NOT_INITIALIZED (0x00010001)
     * by calling glfwWindowHint before glfwInit -> glfw3.dll invokes my_glfw_error_cb! */
    glfwSetErrorCallback(my_glfw_error_cb);
    glfwWindowHint(0x00020004 /* GLFW_VISIBLE */, 0);
    glfwSetErrorCallback(NULL);

    if (g_err_called != 1 || g_err_code != 0x00010001) {
        printf("FAIL: callback hits=%d code=0x%x\n", g_err_called, g_err_code);
        return 3;
    }

    printf("glfw_ffi: PASS\n");
    return 0;
}
