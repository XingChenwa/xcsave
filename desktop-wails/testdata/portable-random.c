/* Build: wasi-sdk clang -O2 -Wl,--strip-all portable-random.c -o portable-random.wasm */
#include <stdio.h>
#include <wasi/api.h>
int main(void) {
    unsigned char value[32];
    if (__wasi_random_get(value, sizeof(value))) return 1;
    printf("{\"status\":200,\"body\":{\"random\":\"");
    for (unsigned int i = 0; i < sizeof(value); i++) printf("%02x", value[i]);
    printf("\"}}");
    return 0;
}
