/*
 * whitebox_sm4.c -- 白盒 SM4 加解密工具（WBX2，按机器绑定）
 *
 * 设计目标：把"一套密文 + 一个固定常量密钥"改成"每机一把密钥"。
 *
 * 旧版（WBX1）的问题：
 *   主密钥是一个硬编码在二进制里的常量。任何人拿到二进制、
 *   或拿到同一份源码构建出的程序，就能解开任何一台机器上的密文。
 *   所谓"白盒"实际只是混淆了一个常量。
 *
 * 新版（WBX2）的做法：
 *   1. 每台机器生成一把随机主密钥，存在 wbx.key（0600），不进二进制；
 *   2. 实际加解密密钥由 (主密钥, 本机 machine-id, 文件 salt) 三者派生，
 *      因此把 wbx.key 和密文一起拷到另一台机器也解不开；
 *   3. 密文头带格式版本，明确区分 WBX1 与 WBX2，
 *      旧格式不再被本程序接受（迁移由一次性 wbx_migrate 完成）。
 *
 * 文件格式（WBX2）：
 *   magic "WBX2"(4) | version(1) | salt(16) | iv(16) | ciphertext | hmac_sm3(32)
 *
 *   总头长 37 字节，尾部 32 字节。
 *   HMAC 覆盖 magic||version||salt||iv||ciphertext，密钥与加密密钥分离派生。
 *
 * 用法：
 *   whitebox_sm4 --keygen <wbx.key>             生成新密钥（已存在则拒绝）
 *   whitebox_sm4 --rekey  <wbx.key> --force     轮换密钥（会覆盖）
 *   whitebox_sm4 --key <wbx.key> <file>         就地加密
 *   whitebox_sm4 --key <wbx.key> <file> <out>   解密到 out
 *   whitebox_sm4 --info <file>                  打印头部信息
 *
 *   未指定 --key 时依次尝试：环境变量 WBX_KEY、/opt/plats_tool/core/conf/wbx.key
 *
 * 退出码：
 *   0 成功
 *   1 加解密失败（格式错误、HMAC 不匹配、机器不匹配等）
 *   2 参数错误
 *   3 密钥文件缺失或非法
 *   4 文件 IO 失败
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <errno.h>
#include <fcntl.h>
#include <unistd.h>
#include <sys/stat.h>

#include <openssl/evp.h>
#include <openssl/rand.h>
#include <openssl/hmac.h>

#define MAGIC          "WBX2"
#define FORMAT_VERSION 2
#define SALT_LEN       16
#define IV_LEN         16
#define HMAC_LEN       32
#define SM4_KEY_LEN    16
#define MASTER_LEN     32

#define HEADER_LEN     (4 + 1 + SALT_LEN + IV_LEN)

#define EXIT_CRYPTO    1
#define EXIT_ARGS      2
#define EXIT_KEY       3
#define EXIT_IO        4

/* ------------------------------------------------------------------------- */
/* 机器标识                                                                  */
/* ------------------------------------------------------------------------- */

/*
 * read_machine_id 读取本机唯一标识。
 *
 * 读取顺序：
 *   1. WBX_ALLOW_MACHINE_ID_OVERRIDE 编译开启时，读环境变量（仅测试构建）；
 *   2. /etc/machine-id（systemd 标准位置）；
 *   3. /var/lib/dbus/machine-id（旧发行版）；
 *   4. hostname（最后的兜底，稳定性差但比"无绑定"好）。
 *
 * 说明：默认构建不定义 WBX_ALLOW_MACHINE_ID_OVERRIDE，
 * 生产二进制无法通过环境变量伪造机器标识。
 */
static int read_machine_id(char *out, size_t cap) {
#ifdef WBX_ALLOW_MACHINE_ID_OVERRIDE
    {
        const char *env = getenv("WBX_MACHINE_ID");
        if (env && env[0]) {
            snprintf(out, cap, "%s", env);
            return 0;
        }
    }
#endif

    const char *paths[] = {"/etc/machine-id", "/var/lib/dbus/machine-id"};
    for (size_t i = 0; i < sizeof(paths) / sizeof(paths[0]); i++) {
        FILE *f = fopen(paths[i], "rb");
        if (!f) {
            continue;
        }
        size_t n = fread(out, 1, cap - 1, f);
        fclose(f);
        if (n == 0) {
            continue;
        }
        out[n] = '\0';
        /* 去掉尾部换行 */
        while (n > 0 && (out[n - 1] == '\n' || out[n - 1] == '\r')) {
            out[--n] = '\0';
        }
        if (n > 0) {
            return 0;
        }
    }

    if (gethostname(out, cap - 1) == 0) {
        out[cap - 1] = '\0';
        if (out[0]) {
            return 0;
        }
    }
    return -1;
}

/* ------------------------------------------------------------------------- */
/* 密钥文件                                                                  */
/* ------------------------------------------------------------------------- */

static int read_master_key(const char *path, unsigned char *out) {
    FILE *f = fopen(path, "rb");
    if (!f) {
        fprintf(stderr, "error: 无法打开密钥文件 '%s': %s\n", path, strerror(errno));
        fprintf(stderr, "       首次部署请先执行：whitebox_sm4 --keygen %s\n", path);
        return EXIT_KEY;
    }
    size_t n = fread(out, 1, MASTER_LEN, f);
    int extra = fgetc(f);
    fclose(f);

    if (n != MASTER_LEN || extra != EOF) {
        fprintf(stderr, "error: 密钥文件 '%s' 长度非法（应为 %d 字节）\n",
                path, MASTER_LEN);
        return EXIT_KEY;
    }
    return 0;
}

static int write_master_key(const char *path, const unsigned char *key) {
    int fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0600);
    if (fd < 0) {
        fprintf(stderr, "error: 无法写入密钥文件 '%s': %s\n", path, strerror(errno));
        return EXIT_KEY;
    }
    size_t off = 0;
    while (off < MASTER_LEN) {
        ssize_t w = write(fd, key + off, MASTER_LEN - off);
        if (w <= 0) {
            close(fd);
            fprintf(stderr, "error: 写入密钥文件失败: %s\n", strerror(errno));
            return EXIT_IO;
        }
        off += (size_t)w;
    }
    /* 落盘后再改权限，避免短暂窗口 */
    if (fchmod(fd, 0600) != 0) {
        close(fd);
        return EXIT_IO;
    }
    if (fsync(fd) != 0) {
        close(fd);
        return EXIT_IO;
    }
    close(fd);
    return 0;
}

/* ------------------------------------------------------------------------- */
/* 密钥派生                                                                  */
/* ------------------------------------------------------------------------- */

/*
 * derive_keys 由 (主密钥, machine_id, salt) 派生 SM4 密钥与 HMAC 密钥。
 *
 * 用 HMAC-SHA256 做主密钥扩展，并给加密/认证两条用途打不同标签，
 * 避免"同一份字节既当加密密钥又当 MAC 密钥"的经典误用。
 *
 * 实现上把 (label || machine_id || 0x00 || salt) 拼成一段内存后单次 HMAC：
 * 一是逻辑更直观，二是避开 OpenSSL 3.x 已弃用的 HMAC_CTX 增量接口。
 */
static int derive_keys(const unsigned char *master,
                       const char *machine_id,
                       const unsigned char *salt,
                       unsigned char *sm4_key,
                       unsigned char *mac_key) {
    size_t mid_len = strlen(machine_id);
    if (mid_len == 0 || mid_len > 255) {
        return -1;
    }

    unsigned char buf[8 + 256 + 1 + SALT_LEN];
    size_t off = 0;

    /* ---- sm4_key ---- */
    memcpy(buf, "WBX2:enc", 8);
    off = 8;
    memcpy(buf + off, machine_id, mid_len);
    off += mid_len;
    buf[off++] = 0x00;
    memcpy(buf + off, salt, SALT_LEN);
    off += SALT_LEN;

    unsigned char out[32];
    unsigned int outlen = 0;
    if (!HMAC(EVP_sha256(), master, MASTER_LEN, buf, off, out, &outlen) ||
        outlen != sizeof(out)) {
        return -1;
    }
    memcpy(sm4_key, out, SM4_KEY_LEN);

    /* ---- mac_key ---- */
    memcpy(buf, "WBX2:mac", 8);
    off = 8;
    memcpy(buf + off, machine_id, mid_len);
    off += mid_len;
    buf[off++] = 0x00;
    memcpy(buf + off, salt, SALT_LEN);
    off += SALT_LEN;

    outlen = 0;
    if (!HMAC(EVP_sha256(), master, MASTER_LEN, buf, off, out, &outlen) ||
        outlen != sizeof(out)) {
        return -1;
    }
    memcpy(mac_key, out, 32);

    return 0;
}

/* ------------------------------------------------------------------------- */
/* 文件 I/O                                                                  */
/* ------------------------------------------------------------------------- */

static int read_file(const char *path, unsigned char **buf, size_t *len) {
    FILE *f = fopen(path, "rb");
    if (!f) {
        fprintf(stderr, "error: 无法打开 '%s': %s\n", path, strerror(errno));
        return EXIT_IO;
    }
    if (fseek(f, 0, SEEK_END) != 0) { fclose(f); return EXIT_IO; }
    long n = ftell(f);
    if (n < 0) { fclose(f); return EXIT_IO; }
    rewind(f);

    unsigned char *p = malloc((size_t)n + 1);
    if (!p) { fclose(f); return EXIT_IO; }

    size_t got = fread(p, 1, (size_t)n, f);
    fclose(f);
    if (got != (size_t)n) {
        free(p);
        fprintf(stderr, "error: 读取 '%s' 不完整\n", path);
        return EXIT_IO;
    }
    *buf = p;
    *len = got;
    return 0;
}

static int write_file_mode(const char *path, const unsigned char *buf, size_t len,
                           mode_t mode) {
    int fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, mode);
    if (fd < 0) {
        fprintf(stderr, "error: 无法写入 '%s': %s\n", path, strerror(errno));
        return EXIT_IO;
    }
    size_t off = 0;
    while (off < len) {
        ssize_t w = write(fd, buf + off, len - off);
        if (w <= 0) {
            close(fd);
            fprintf(stderr, "error: 写入 '%s' 失败: %s\n", path, strerror(errno));
            return EXIT_IO;
        }
        off += (size_t)w;
    }
    fchmod(fd, mode);
    fsync(fd);
    close(fd);
    return 0;
}

/* ------------------------------------------------------------------------- */
/* HMAC-SM3                                                                  */
/* ------------------------------------------------------------------------- */

static int compute_hmac(const unsigned char *mac_key,
                        const unsigned char *data, size_t len,
                        unsigned char *out) {
    unsigned int outlen = 0;
    unsigned char *r = HMAC(EVP_sm3(), mac_key, 32, data, len, out, &outlen);
    return (r && outlen == HMAC_LEN) ? 0 : -1;
}

/* ------------------------------------------------------------------------- */
/* 加密 / 解密                                                               */
/* ------------------------------------------------------------------------- */

static int sm4_crypt(int enc, const unsigned char *key, const unsigned char *iv,
                     const unsigned char *in, size_t inlen,
                     unsigned char **out, size_t *outlen) {
    EVP_CIPHER_CTX *ctx = EVP_CIPHER_CTX_new();
    if (!ctx) return -1;

    int ok = 0;
    unsigned char *buf = malloc(inlen + EVP_MAX_BLOCK_LENGTH);
    if (!buf) { EVP_CIPHER_CTX_free(ctx); return -1; }

    int l1 = 0, l2 = 0;
    if (EVP_CipherInit_ex(ctx, EVP_sm4_cbc(), NULL, key, iv, enc) != 1) goto done;
    if (EVP_CipherUpdate(ctx, buf, &l1, in, (int)inlen) != 1) goto done;
    if (EVP_CipherFinal_ex(ctx, buf + l1, &l2) != 1) goto done;

    *out = buf;
    *outlen = (size_t)(l1 + l2);
    buf = NULL;
    ok = 1;

done:
    free(buf);
    EVP_CIPHER_CTX_free(ctx);
    return ok ? 0 : -1;
}

static int do_encrypt(const char *keypath, const char *path) {
    unsigned char master[MASTER_LEN];
    int rc = read_master_key(keypath, master);
    if (rc != 0) return rc;

    unsigned char *plain = NULL;
    size_t plainlen = 0;
    rc = read_file(path, &plain, &plainlen);
    if (rc != 0) return rc;

    if (plainlen >= 4 && memcmp(plain, MAGIC, 4) == 0) {
        fprintf(stderr, "error: '%s' 已是 WBX2 密文，无需重复加密\n", path);
        free(plain);
        return EXIT_CRYPTO;
    }

    char machine_id[256];
    if (read_machine_id(machine_id, sizeof(machine_id)) != 0) {
        fprintf(stderr, "error: 无法读取机器标识，拒绝在无绑定状态下加密\n");
        free(plain);
        return EXIT_CRYPTO;
    }

    unsigned char salt[SALT_LEN], iv[IV_LEN];
    if (RAND_bytes(salt, sizeof(salt)) != 1 ||
        RAND_bytes(iv, sizeof(iv)) != 1) {
        fprintf(stderr, "error: 生成随机数失败\n");
        free(plain);
        return EXIT_CRYPTO;
    }

    unsigned char sm4_key[SM4_KEY_LEN], mac_key[32];
    if (derive_keys(master, machine_id, salt, sm4_key, mac_key) != 0) {
        fprintf(stderr, "error: 密钥派生失败\n");
        free(plain);
        return EXIT_CRYPTO;
    }

    unsigned char *ct = NULL;
    size_t ctlen = 0;
    if (sm4_crypt(1, sm4_key, iv, plain, plainlen, &ct, &ctlen) != 0) {
        fprintf(stderr, "error: SM4 加密失败\n");
        free(plain);
        return EXIT_CRYPTO;
    }
    free(plain);

    size_t total = HEADER_LEN + ctlen + HMAC_LEN;
    unsigned char *out = malloc(total);
    if (!out) { free(ct); return EXIT_IO; }

    memcpy(out, MAGIC, 4);
    out[4] = (unsigned char)FORMAT_VERSION;
    memcpy(out + 5, salt, SALT_LEN);
    memcpy(out + 5 + SALT_LEN, iv, IV_LEN);
    memcpy(out + HEADER_LEN, ct, ctlen);
    free(ct);

    unsigned char mac[HMAC_LEN];
    if (compute_hmac(mac_key, out, HEADER_LEN + ctlen, mac) != 0) {
        fprintf(stderr, "error: HMAC-SM3 计算失败\n");
        free(out);
        return EXIT_CRYPTO;
    }
    memcpy(out + HEADER_LEN + ctlen, mac, HMAC_LEN);

    rc = write_file_mode(path, out, total, 0600);
    free(out);
    return rc;
}

static int do_decrypt(const char *keypath, const char *inpath, const char *outpath) {
    unsigned char master[MASTER_LEN];
    int rc = read_master_key(keypath, master);
    if (rc != 0) return rc;

    unsigned char *in = NULL;
    size_t inlen = 0;
    rc = read_file(inpath, &in, &inlen);
    if (rc != 0) return rc;

    if (inlen < (size_t)(HEADER_LEN + HMAC_LEN)) {
        fprintf(stderr, "error: '%s' 太短，不是有效 WBX2 文件\n", inpath);
        free(in);
        return EXIT_CRYPTO;
    }
    if (memcmp(in, MAGIC, 4) != 0) {
        if (memcmp(in, "WBX1", 4) == 0) {
            fprintf(stderr,
                "error: '%s' 是旧版 WBX1 格式，本版本不再支持。\n"
                "       请先运行一次性迁移工具 wbx_migrate 转换为 WBX2。\n", inpath);
        } else {
            fprintf(stderr, "error: '%s' 魔数不是 WBX2\n", inpath);
        }
        free(in);
        return EXIT_CRYPTO;
    }
    if (in[4] != (unsigned char)FORMAT_VERSION) {
        fprintf(stderr, "error: 不支持的 WBX2 子版本 %u\n", in[4]);
        free(in);
        return EXIT_CRYPTO;
    }

    char machine_id[256];
    if (read_machine_id(machine_id, sizeof(machine_id)) != 0) {
        fprintf(stderr, "error: 无法读取机器标识\n");
        free(in);
        return EXIT_CRYPTO;
    }

    const unsigned char *salt = in + 5;
    const unsigned char *iv = in + 5 + SALT_LEN;
    size_t ctlen = inlen - HEADER_LEN - HMAC_LEN;
    const unsigned char *ct = in + HEADER_LEN;
    const unsigned char *mac = in + HEADER_LEN + ctlen;

    unsigned char sm4_key[SM4_KEY_LEN], mac_key[32];
    if (derive_keys(master, machine_id, salt, sm4_key, mac_key) != 0) {
        fprintf(stderr, "error: 密钥派生失败\n");
        free(in);
        return EXIT_CRYPTO;
    }

    unsigned char expect[HMAC_LEN];
    if (compute_hmac(mac_key, in, HEADER_LEN + ctlen, expect) != 0) {
        fprintf(stderr, "error: HMAC-SM3 计算失败\n");
        free(in);
        return EXIT_CRYPTO;
    }
    if (CRYPTO_memcmp(expect, mac, HMAC_LEN) != 0) {
        fprintf(stderr,
            "error: HMAC 校验失败 -- 文件已损坏、密钥不匹配，\n"
            "       或该密文是在另一台机器上加密的（WBX2 按机器绑定）。\n");
        free(in);
        return EXIT_CRYPTO;
    }

    unsigned char *plain = NULL;
    size_t plainlen = 0;
    if (sm4_crypt(0, sm4_key, iv, ct, ctlen, &plain, &plainlen) != 0) {
        fprintf(stderr, "error: SM4 解密失败\n");
        free(in);
        return EXIT_CRYPTO;
    }
    free(in);

    rc = write_file_mode(outpath, plain, plainlen, 0600);
    free(plain);
    return rc;
}

/* ------------------------------------------------------------------------- */
/* 密钥生成 / 信息                                                           */
/* ------------------------------------------------------------------------- */

static int do_keygen(const char *path, int force) {
    if (!force) {
        struct stat st;
        if (stat(path, &st) == 0) {
            fprintf(stderr,
                "error: 密钥文件已存在 '%s'。\n"
                "       覆盖会导致该机器上所有 WBX2 密文无法解密。\n"
                "       确需轮换请使用 --rekey 并配合迁移流程。\n", path);
            return EXIT_KEY;
        }
    }
    unsigned char key[MASTER_LEN];
    if (RAND_bytes(key, sizeof(key)) != 1) {
        fprintf(stderr, "error: 生成随机密钥失败\n");
        return EXIT_CRYPTO;
    }
    int rc = write_master_key(path, key);
    if (rc == 0) {
        printf("已生成密钥：%s（权限 0600）\n", path);
    }
    return rc;
}

static int do_info(const char *path) {
    unsigned char *in = NULL;
    size_t inlen = 0;
    int rc = read_file(path, &in, &inlen);
    if (rc != 0) return rc;

    if (inlen < (size_t)(HEADER_LEN + HMAC_LEN)) {
        printf("文件：%s\n长度：%zu（过短）\n", path, inlen);
        free(in);
        return EXIT_CRYPTO;
    }
    printf("文件：%s\n长度：%zu\n魔数：%.4s\n", path, inlen, in);
    if (memcmp(in, MAGIC, 4) == 0) {
        printf("版本：%u\n密文长度：%zu\n", in[4], inlen - HEADER_LEN - HMAC_LEN);
    } else if (memcmp(in, "WBX1", 4) == 0) {
        printf("版本：旧版 WBX1（需迁移）\n");
    } else {
        printf("版本：未知\n");
    }
    free(in);
    return 0;
}

/* ------------------------------------------------------------------------- */
/* main                                                                      */
/* ------------------------------------------------------------------------- */

static void print_usage(const char *prog) {
    fprintf(stderr,
        "usage:\n"
        "  %s --keygen <wbx.key>             生成新密钥\n"
        "  %s --rekey  <wbx.key> --force     轮换密钥\n"
        "  %s [--key <wbx.key>] <file>       就地加密\n"
        "  %s [--key <wbx.key>] <file> <out> 解密\n"
        "  %s --info <file>                  查看文件头\n"
        "\n未指定 --key 时依次尝试环境变量 WBX_KEY、%s\n",
        prog, prog, prog, prog, prog, "/opt/plats_tool/core/conf/wbx.key");
}

static const char *resolve_key_path(const char *explicit_path) {
    if (explicit_path && explicit_path[0]) {
        return explicit_path;
    }
    const char *env = getenv("WBX_KEY");
    if (env && env[0]) {
        return env;
    }
    return "/opt/plats_tool/core/conf/wbx.key";
}

int main(int argc, char **argv) {
    const char *key_path = NULL;
    const char *positional[2] = {NULL, NULL};
    int npos = 0;
    int keygen = 0, rekey = 0, info = 0, force = 0;

    for (int i = 1; i < argc; i++) {
        const char *a = argv[i];
        if (strcmp(a, "--keygen") == 0) {
            keygen = 1;
        } else if (strcmp(a, "--rekey") == 0) {
            rekey = 1;
        } else if (strcmp(a, "--info") == 0) {
            info = 1;
        } else if (strcmp(a, "--force") == 0) {
            force = 1;
        } else if (strcmp(a, "--key") == 0) {
            if (i + 1 >= argc) {
                fprintf(stderr, "error: --key 缺少参数\n");
                return EXIT_ARGS;
            }
            key_path = argv[++i];
        } else if (strncmp(a, "--", 2) == 0) {
            fprintf(stderr, "error: 未知选项 %s\n", a);
            return EXIT_ARGS;
        } else {
            if (npos >= 2) {
                fprintf(stderr, "error: 位置参数过多\n");
                return EXIT_ARGS;
            }
            positional[npos++] = a;
        }
    }

    if (keygen || rekey) {
        const char *p = key_path ? key_path : positional[0];
        if (!p) {
            print_usage(argv[0]);
            return EXIT_ARGS;
        }
        /*
         * 轮换密钥会作废本机所有既有 WBX2 密文（旧密文再也解不开），
         * 属于不可逆操作。因此 --rekey 也要求显式 --force，
         * 避免把 --rekey 误当 --keygen 用。
         */
        if (rekey && !force) {
            fprintf(stderr,
                "error: --rekey 会作废本机所有既有 WBX2 密文。\n"
                "       确认轮换请加 --force，并先准备好迁移/重加密流程。\n");
            return EXIT_KEY;
        }
        return do_keygen(p, rekey && force);
    }

    if (info) {
        const char *p = positional[0] ? positional[0] : key_path;
        if (!p) {
            print_usage(argv[0]);
            return EXIT_ARGS;
        }
        return do_info(p);
    }

    if (npos == 0) {
        print_usage(argv[0]);
        return EXIT_ARGS;
    }

    const char *keyfile = resolve_key_path(key_path);

    if (npos == 1) {
        return do_encrypt(keyfile, positional[0]);
    }
    return do_decrypt(keyfile, positional[0], positional[1]);
}
