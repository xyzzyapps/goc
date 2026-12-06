/* Pure-C99 non-OpenSSL TLS crypto primitives test (SHA-256 FIPS 180-4,
 * HMAC-SHA256 RFC 4231, ChaCha20 RFC 8439, constant-time vtable engine).
 * Stress-tests 32-bit unsigned wraps, bit rotations, multi-block streaming,
 * and function-pointer crypto vtables across both --go and native backends. */
#include <stdio.h>
#include <stdint.h>
#include <string.h>

static uint32_t rotr32(uint32_t x, unsigned n) { return (x >> n) | (x << (32u - n)); }
static uint32_t rotl32(uint32_t x, unsigned n) { return (x << n) | (x >> (32u - n)); }

static uint32_t load_be32(const uint8_t *p) {
    return ((uint32_t)p[0] << 24) | ((uint32_t)p[1] << 16) |
           ((uint32_t)p[2] << 8)  |  (uint32_t)p[3];
}
static void store_be32(uint8_t *p, uint32_t v) {
    p[0] = (uint8_t)(v >> 24); p[1] = (uint8_t)(v >> 16);
    p[2] = (uint8_t)(v >> 8);  p[3] = (uint8_t)v;
}
static uint32_t load_le32(const uint8_t *p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) |
           ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}
static void store_le32(uint8_t *p, uint32_t v) {
    p[0] = (uint8_t)v; p[1] = (uint8_t)(v >> 8);
    p[2] = (uint8_t)(v >> 16); p[3] = (uint8_t)(v >> 24);
}

/* --- BearSSL-style vtable hash abstraction + SHA-256 --- */
typedef struct {
    void (*init)(void *ctx);
    void (*update)(void *ctx, const void *data, size_t len);
    void (*out)(const void *ctx, void *dst);
    size_t digest_len;
} hash_vtable;

typedef struct {
    const hash_vtable *vt;
    uint32_t h[8];
    uint8_t buf[64];
    uint64_t total;
    size_t buflen;
} sha256_ctx;

static const uint32_t sha256_k[64] = {
    0x428a2f98u,0x71374491u,0xb5c0fbcfu,0xe9b5dba5u,0x3956c25bu,0x59f111f1u,0x923f82a4u,0xab1c5ed5u,
    0xd807aa98u,0x12835b01u,0x243185beu,0x550c7dc3u,0x72be5d74u,0x80deb1feu,0x9bdc06a7u,0xc19bf174u,
    0xe49b69c1u,0xefbe4786u,0x0fc19dc6u,0x240ca1ccu,0x2de92c6fu,0x4a7484aau,0x5cb0a9dcu,0x76f988dau,
    0x983e5152u,0xa831c66du,0xb00327c8u,0xbf597fc7u,0xc6e00bf3u,0xd5a79147u,0x06ca6351u,0x14292967u,
    0x27b70a85u,0x2e1b2138u,0x4d2c6dfcu,0x53380d13u,0x650a7354u,0x766a0abbu,0x81c2c92eu,0x92722c85u,
    0xa2bfe8a1u,0xa81a664bu,0xc24b8b70u,0xc76c51a3u,0xd192e819u,0xd6990624u,0xf40e3585u,0x106aa070u,
    0x19a4c116u,0x1e376c08u,0x2748774cu,0x34b0bcb5u,0x391c0cb3u,0x4ed8aa4au,0x5b9cca4fu,0x682e6ff3u,
    0x748f82eeu,0x78a5636fu,0x84c87814u,0x8cc70208u,0x90befffau,0xa4506cebu,0xbef9a3f7u,0xc67178f2u
};

static void sha256_compress(uint32_t h[8], const uint8_t block[64]) {
    uint32_t w[64];
    for (int i = 0; i < 16; i++) w[i] = load_be32(block + i * 4);
    for (int i = 16; i < 64; i++) {
        uint32_t s0 = rotr32(w[i - 15], 7) ^ rotr32(w[i - 15], 18) ^ (w[i - 15] >> 3);
        uint32_t s1 = rotr32(w[i - 2], 17) ^ rotr32(w[i - 2], 19) ^ (w[i - 2] >> 10);
        w[i] = w[i - 16] + s0 + w[i - 7] + s1;
    }
    uint32_t a = h[0], b = h[1], c = h[2], d = h[3];
    uint32_t e = h[4], f = h[5], g = h[6], hh = h[7];
    for (int i = 0; i < 64; i++) {
        uint32_t S1 = rotr32(e, 6) ^ rotr32(e, 11) ^ rotr32(e, 25);
        uint32_t ch = (e & f) ^ ((~e) & g);
        uint32_t t1 = hh + S1 + ch + sha256_k[i] + w[i];
        uint32_t S0 = rotr32(a, 2) ^ rotr32(a, 13) ^ rotr32(a, 22);
        uint32_t maj = (a & b) ^ (a & c) ^ (b & c);
        uint32_t t2 = S0 + maj;
        hh = g; g = f; f = e; e = d + t1;
        d = c; c = b; b = a; a = t1 + t2;
    }
    h[0] += a; h[1] += b; h[2] += c; h[3] += d;
    h[4] += e; h[5] += f; h[6] += g; h[7] += hh;
}

static void sha256_init(void *vctx) {
    sha256_ctx *c = (sha256_ctx *)vctx;
    c->h[0] = 0x6a09e667u; c->h[1] = 0xbb67ae85u; c->h[2] = 0x3c6ef372u; c->h[3] = 0xa54ff53au;
    c->h[4] = 0x510e527fu; c->h[5] = 0x9b05688cu; c->h[6] = 0x1f83d9abu; c->h[7] = 0x5be0cd19u;
    c->total = 0; c->buflen = 0;
}

static void sha256_update(void *vctx, const void *data, size_t len) {
    sha256_ctx *c = (sha256_ctx *)vctx;
    const uint8_t *p = (const uint8_t *)data;
    c->total += len;
    while (len > 0) {
        size_t take = 64 - c->buflen;
        if (take > len) take = len;
        memcpy(c->buf + c->buflen, p, take);
        c->buflen += take; p += take; len -= take;
        if (c->buflen == 64) {
            sha256_compress(c->h, c->buf);
            c->buflen = 0;
        }
    }
}

static void sha256_out(const void *vctx, void *dst) {
    sha256_ctx tmp = *(const sha256_ctx *)vctx;
    uint64_t bits = tmp.total * 8ULL;
    uint8_t pad = 0x80;
    sha256_update(&tmp, &pad, 1);
    uint8_t zero = 0;
    while (tmp.buflen != 56) sha256_update(&tmp, &zero, 1);
    uint8_t lenb[8];
    store_be32(lenb, (uint32_t)(bits >> 32));
    store_be32(lenb + 4, (uint32_t)bits);
    sha256_update(&tmp, lenb, 8);
    for (int i = 0; i < 8; i++) store_be32((uint8_t *)dst + i * 4, tmp.h[i]);
}

static const hash_vtable sha256_vt = { sha256_init, sha256_update, sha256_out, 32 };

static void hmac_sha256(const uint8_t *key, size_t klen,
                        const uint8_t *msg, size_t mlen, uint8_t out[32]) {
    uint8_t kblock[64];
    memset(kblock, 0, 64);
    if (klen > 64) {
        sha256_ctx kc; kc.vt = &sha256_vt;
        kc.vt->init(&kc); kc.vt->update(&kc, key, klen); kc.vt->out(&kc, kblock);
    } else {
        memcpy(kblock, key, klen);
    }
    uint8_t ipad[64], opad[64];
    for (int i = 0; i < 64; i++) { ipad[i] = kblock[i] ^ 0x36; opad[i] = kblock[i] ^ 0x5c; }
    sha256_ctx ic; ic.vt = &sha256_vt;
    ic.vt->init(&ic); ic.vt->update(&ic, ipad, 64); ic.vt->update(&ic, msg, mlen);
    uint8_t inner[32]; ic.vt->out(&ic, inner);
    sha256_ctx oc; oc.vt = &sha256_vt;
    oc.vt->init(&oc); oc.vt->update(&oc, opad, 64); oc.vt->update(&oc, inner, 32);
    oc.vt->out(&oc, out);
}

/* --- ChaCha20 RFC 8439 quarter-round & block --- */
#define QR(a,b,c,d) do { \
    a += b; d ^= a; d = rotl32(d, 16); \
    c += d; b ^= c; b = rotl32(b, 12); \
    a += b; d ^= a; d = rotl32(d, 8);  \
    c += d; b ^= c; b = rotl32(b, 7);  \
} while (0)

static void chacha20_block(const uint8_t key[32], uint32_t counter,
                           const uint8_t nonce[12], uint8_t out[64]) {
    uint32_t st[16], x[16];
    st[0] = 0x61707865u; st[1] = 0x3320646eu; st[2] = 0x79622d32u; st[3] = 0x6b206574u;
    for (int i = 0; i < 8; i++) st[4 + i] = load_le32(key + i * 4);
    st[12] = counter;
    for (int i = 0; i < 3; i++) st[13 + i] = load_le32(nonce + i * 4);
    memcpy(x, st, sizeof(st));
    for (int r = 0; r < 10; r++) {
        QR(x[0], x[4], x[8],  x[12]); QR(x[1], x[5], x[9],  x[13]);
        QR(x[2], x[6], x[10], x[14]); QR(x[3], x[7], x[11], x[15]);
        QR(x[0], x[5], x[10], x[15]); QR(x[1], x[6], x[11], x[12]);
        QR(x[2], x[7], x[8],  x[13]); QR(x[3], x[4], x[9],  x[14]);
    }
    for (int i = 0; i < 16; i++) store_le32(out + i * 4, x[i] + st[i]);
}

static void hex_encode(const uint8_t *in, size_t n, char *out) {
    static const char hd[] = "0123456789abcdef";
    for (size_t i = 0; i < n; i++) {
        out[i * 2] = hd[in[i] >> 4];
        out[i * 2 + 1] = hd[in[i] & 0xF];
    }
    out[n * 2] = '\0';
}

int main(void) {
    /* 1. SHA-256("abc") FIPS 180-4 vector */
    sha256_ctx sc; sc.vt = &sha256_vt;
    sc.vt->init(&sc);
    sc.vt->update(&sc, "abc", 3);
    uint8_t dig[32]; char hex[65];
    sc.vt->out(&sc, dig);
    hex_encode(dig, 32, hex);
    if (strcmp(hex, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad") != 0) {
        printf("FAIL: sha256(abc) = %s\n", hex);
        return 1;
    }

    /* 2. HMAC-SHA256 RFC 4231 test case 2: key="Jefe", data="what do ya want for nothing?" */
    uint8_t mac[32];
    hmac_sha256((const uint8_t *)"Jefe", 4,
                (const uint8_t *)"what do ya want for nothing?", 28, mac);
    hex_encode(mac, 32, hex);
    if (strcmp(hex, "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843") != 0) {
        printf("FAIL: hmac-sha256 = %s\n", hex);
        return 2;
    }

    /* 3. ChaCha20 RFC 8439 section 2.3.2 test vector */
    uint8_t key[32];
    for (int i = 0; i < 32; i++) key[i] = (uint8_t)i;
    uint8_t nonce[12] = { 0x00,0x00,0x00,0x09, 0x00,0x00,0x00,0x4a, 0x00,0x00,0x00,0x00 };
    uint8_t block[64];
    chacha20_block(key, 1, nonce, block);
    if (block[0] != 0x10 || block[1] != 0xf1 || block[2] != 0xe7 || block[3] != 0xe4 ||
        block[60] != 0xa2 || block[61] != 0x50 || block[62] != 0x3c || block[63] != 0x4e) {
        printf("FAIL: chacha20 RFC 8439 mismatch (%02x %02x ... %02x %02x)\n",
               block[0], block[1], block[62], block[63]);
        return 3;
    }

    printf("tls_crypto_self: PASS\n");
    return 0;
}
