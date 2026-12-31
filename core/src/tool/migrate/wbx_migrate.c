/*
 * wbx_migrate.c -- WBX1 -> WBX2 一次性迁移工具
 *
 * ★★ 本工具是临时产物，只应在升级窗口内存在 ★★
 *
 * 它必须内置 WBX1 的旧主密钥才能解开存量密文。这个密钥的存在本身就是
 * 旧方案的安全缺陷（人人可解的共享常量），因此：
 *   - 迁移完成后**必须立即删除本工具及其二进制**；
 *   - 不要把它打进正式发布包；
 *   - 不要把它留在客户机器的任何目录里。
 *
 * 做三件事：
 *   1. 用旧主密钥解密 WBX1 密文；
 *   2. 用新的每机主密钥 + machine-id 重新加密为 WBX2；
 *   3. 覆盖原文件前先备份为 <file>.wbx1.bak，失败则回滚。
 *
 * 幂等：已是 WBX2 的文件跳过；明文文件只告警不处理（除非 --encrypt-plain）。
 *
 * 用法：
 *   wbx_migrate --key <wbx.key> --scan <dir> [--dry-run] [--encrypt-plain]
 *   wbx_migrate --key <wbx.key> <file> [<file>...]
 *
 * 退出码：
 *   0 全部成功（或无文件需要迁移）
 *   1 存在失败文件
 *   2 参数错误
 *   3 新密钥不可用
 *   4 IO 错误
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <errno.h>
#include <fcntl.h>
#include <unistd.h>
#include <dirent.h>
#include <sys/stat.h>

#include <openssl/evp.h>
#include <openssl/rand.h>
#include <openssl/sha.h>
#include <openssl/hmac.h>
#include <openssl/crypto.h>

/* ---------------- 旧版 WBX1 参数（仅本工具使用） ---------------- */

#define OLD_MAGIC     "WBX1"
#define OLD_SALT_LEN  16
#define OLD_IV_LEN    16
#define OLD_HMAC_LEN  32
#define SM4_KEY_LEN   16

/*
 * LEGACY_MASTER：旧版硬编码主密钥。
 *
 * 与 git 历史中 whitebox_sm4.c 的 WB_MASTER 完全一致，一个字节都不能改，
 * 否则解不开客户既有密文。
 */
static const unsigned char LEGACY_MASTER[32] = {
    0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,
    0x39,0x30,0x41,0x42,0x43,0x44,0x45,0x46,
    0x10,0x20,0x30,0x40,0x50,0x60,0x70,0x80,
    0x90,0xA0,0xB0,0xC0,0xD0,0xE0,0xF0,0x11
};

/* ---------------- 新版 WBX2 参数 ---------------- */

#define NEW_MAGIC      "WBX2"
#define NEW_VERSION    2
#define NEW_SALT_LEN   16
#define NEW_IV_LEN     16
#define NEW_HMAC_LEN   32
#define MASTER_LEN     32

#define NEW_HEADER_LEN (4 + 1 + NEW_SALT_LEN + NEW_IV_LEN)

/* ---------------- 统计 ---------------- */

static int n_migrated = 0;
static int n_skipped_wbx2 = 0;
static int n_plain = 0;
static int n_failed = 0;

/* ---------------- 机器标识 ---------------- */

static int read_machine_id(char *out, size_t cap) {
    const char *paths[] = {"/etc/machine-id", "/var/lib/dbus/machine-id"};
    for (size_t i = 0; i < sizeof(paths) / sizeof(paths[0]); i++) {
        FILE *f = fopen(paths[i], "rb");
        if (!f) continue;
        size_t n = fread(out, 1, cap - 1, f);
        fclose(f);
        if (n == 0) continue;
        out[n] = '\0';
        while (n > 0 && (out[n - 1] == '\n' || out[n - 1] == '\r')) {
            out[--n] = '\0';
        }
        if (n > 0) return 0;
    }
    if (gethostname(out, cap - 1) == 0) {
        out[cap - 1] = '\0';
        if (out[0]) return 0;
    }
    return -1;
}

/* ---------------- 文件 I/O ---------------- */

static int read_file(const char *path, unsigned char **buf, size_t *len) {
    FILE *f = fopen(path, "rb");
    if (!f) return -1;
    if (fseek(f, 0, SEEK_END) != 0) { fclose(f); return -1; }
    long n = ftell(f);
    if (n < 0) { fclose(f); return -1; }
    rewind(f);
    unsigned char *p = malloc((size_t)n + 1);
    if (!p) { fclose(f); return -1; }
    size_t got = fread(p, 1, (size_t)n, f);
    fclose(f);
    if (got != (size_t)n) { free(p); return -1; }
    *buf = p;
    *len = got;
    return 0;
}

static int write_atomic(const char *path, const unsigned char *buf, size_t len,
                        mode_t mode) {
    char tmp[4096];
    if (snprintf(tmp, sizeof(tmp), "%s.migrate.tmp", path) >= (int)sizeof(tmp)) {
        return -1;
    }
    int fd = open(tmp, O_WRONLY | O_CREAT | O_TRUNC, mode);
    if (fd < 0) return -1;
    size_t off = 0;
    while (off < len) {
        ssize_t w = write(fd, buf + off, len - off);
        if (w <= 0) { close(fd); unlink(tmp); return -1; }
        off += (size_t)w;
    }
    fchmod(fd, mode);
    fsync(fd);
    close(fd);
    if (rename(tmp, path) != 0) { unlink(tmp); return -1; }
    return 0;
}

/* ---------------- 加解密原语 ---------------- */

static int sm4_crypt(int enc, const unsigned char *key, const unsigned char *iv,
                     const unsigned char *in, size_t inlen,
                     unsigned char **out, size_t *outlen) {
    EVP_CIPHER_CTX *ctx = EVP_CIPHER_CTX_new();
    if (!ctx) return -1;

    unsigned char *buf = malloc(inlen + EVP_MAX_BLOCK_LENGTH);
    if (!buf) { EVP_CIPHER_CTX_free(ctx); return -1; }

    int l1 = 0, l2 = 0, ok = 0;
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

/* ---- WBX1 解密（与旧版实现逐字节一致） ---- */

static int wbx1_decrypt(const unsigned char *in, size_t inlen,
                        unsigned char **plain, size_t *plainlen) {
    if (inlen < (size_t)(4 + OLD_SALT_LEN + OLD_IV_LEN + OLD_HMAC_LEN)) return -1;
    if (memcmp(in, OLD_MAGIC, 4) != 0) return -1;

    const unsigned char *salt = in + 4;
    const unsigned char *iv = in + 4 + OLD_SALT_LEN;
    size_t ctlen = inlen - 4 - OLD_SALT_LEN - OLD_IV_LEN - OLD_HMAC_LEN;
    const unsigned char *ct = in + 4 + OLD_SALT_LEN + OLD_IV_LEN;
    const unsigned char *mac = ct + ctlen;

    /* key_material = SHA256(MASTER || salt); sm4key = km[0:16]; hmackey = SHA256(km) */
    unsigned char km[32], hmackey[32], sm4key[SM4_KEY_LEN];
    unsigned char seed[32 + OLD_SALT_LEN];
    memcpy(seed, LEGACY_MASTER, 32);
    memcpy(seed + 32, salt, OLD_SALT_LEN);
    SHA256(seed, sizeof(seed), km);
    memcpy(sm4key, km, SM4_KEY_LEN);
    SHA256(km, 32, hmackey);

    unsigned char calc[32];
    unsigned int calc_len = 0;
    if (!HMAC(EVP_sm3(), hmackey, 32, in,
              4 + OLD_SALT_LEN + OLD_IV_LEN + ctlen, calc, &calc_len)) {
        return -1;
    }
    if (calc_len != OLD_HMAC_LEN || CRYPTO_memcmp(calc, mac, OLD_HMAC_LEN) != 0) {
        return -2; /* HMAC 不匹配：文件损坏或不是本方案的密文 */
    }

    return sm4_crypt(0, sm4key, iv, ct, ctlen, plain, plainlen);
}

/* ---- WBX2 加密（与新 whitebox_sm4 同算法） ---- */

static int derive_wbx2(const unsigned char *master, const char *machine_id,
                       const unsigned char *salt,
                       unsigned char *sm4_key, unsigned char *mac_key) {
    size_t mid = strlen(machine_id);
    if (mid == 0 || mid > 255) return -1;

    unsigned char buf[8 + 256 + 1 + NEW_SALT_LEN];
    unsigned char out[32];
    unsigned int outlen = 0;

    memcpy(buf, "WBX2:enc", 8);
    size_t off = 8;
    memcpy(buf + off, machine_id, mid); off += mid;
    buf[off++] = 0x00;
    memcpy(buf + off, salt, NEW_SALT_LEN); off += NEW_SALT_LEN;
    if (!HMAC(EVP_sha256(), master, MASTER_LEN, buf, off, out, &outlen) ||
        outlen != 32) return -1;
    memcpy(sm4_key, out, SM4_KEY_LEN);

    memcpy(buf, "WBX2:mac", 8);
    off = 8;
    memcpy(buf + off, machine_id, mid); off += mid;
    buf[off++] = 0x00;
    memcpy(buf + off, salt, NEW_SALT_LEN); off += NEW_SALT_LEN;
    outlen = 0;
    if (!HMAC(EVP_sha256(), master, MASTER_LEN, buf, off, out, &outlen) ||
        outlen != 32) return -1;
    memcpy(mac_key, out, 32);
    return 0;
}

static int wbx2_encrypt(const unsigned char *master, const char *machine_id,
                        const unsigned char *plain, size_t plainlen,
                        unsigned char **out, size_t *outlen) {
    unsigned char salt[NEW_SALT_LEN], iv[NEW_IV_LEN];
    if (RAND_bytes(salt, sizeof(salt)) != 1) return -1;
    if (RAND_bytes(iv, sizeof(iv)) != 1) return -1;

    unsigned char sm4_key[SM4_KEY_LEN], mac_key[32];
    if (derive_wbx2(master, machine_id, salt, sm4_key, mac_key) != 0) return -1;

    unsigned char *ct = NULL;
    size_t ctlen = 0;
    if (sm4_crypt(1, sm4_key, iv, plain, plainlen, &ct, &ctlen) != 0) return -1;

    size_t total = NEW_HEADER_LEN + ctlen + NEW_HMAC_LEN;
    unsigned char *buf = malloc(total);
    if (!buf) { free(ct); return -1; }

    memcpy(buf, NEW_MAGIC, 4);
    buf[4] = (unsigned char)NEW_VERSION;
    memcpy(buf + 5, salt, NEW_SALT_LEN);
    memcpy(buf + 5 + NEW_SALT_LEN, iv, NEW_IV_LEN);
    memcpy(buf + NEW_HEADER_LEN, ct, ctlen);
    free(ct);

    unsigned int maclen = 0;
    unsigned char mac[32];
    if (!HMAC(EVP_sm3(), mac_key, 32, buf, NEW_HEADER_LEN + ctlen, mac, &maclen) ||
        maclen != 32) {
        free(buf);
        return -1;
    }
    memcpy(buf + NEW_HEADER_LEN + ctlen, mac, NEW_HMAC_LEN);

    *out = buf;
    *outlen = total;
    return 0;
}

/* ---------------- 单文件迁移 ---------------- */

static int migrate_file(const char *path, const unsigned char *master,
                        const char *machine_id, int dry_run, int encrypt_plain) {
    unsigned char *in = NULL;
    size_t inlen = 0;

    if (read_file(path, &in, &inlen) != 0) {
        fprintf(stderr, "  [FAIL] %s: 读取失败 (%s)\n", path, strerror(errno));
        n_failed++;
        return -1;
    }

    if (inlen >= 4 && memcmp(in, NEW_MAGIC, 4) == 0) {
        n_skipped_wbx2++;
        free(in);
        return 0;
    }

    int is_wbx1 = (inlen >= 4 && memcmp(in, OLD_MAGIC, 4) == 0);

    if (!is_wbx1 && !encrypt_plain) {
        /* 看起来是明文：不擅自加密，先报告，由运维决定 */
        n_plain++;
        fprintf(stderr, "  [SKIP] %s: 不是 WBX1 密文，疑似明文，已跳过"
                        "（如确需加密请加 --encrypt-plain）\n", path);
        free(in);
        return 0;
    }

    unsigned char *plain = NULL;
    size_t plainlen = 0;

    if (is_wbx1) {
        int rc = wbx1_decrypt(in, inlen, &plain, &plainlen);
        if (rc != 0) {
            fprintf(stderr, "  [FAIL] %s: %s\n", path,
                    rc == -2 ? "WBX1 HMAC 校验失败（文件损坏或非本方案密文）"
                             : "WBX1 解密失败");
            free(in);
            n_failed++;
            return -1;
        }
    } else {
        /* 明文：直接当 plain 使用 */
        plain = in;
        plainlen = inlen;
        in = NULL;
    }
    free(in);

    unsigned char *enc = NULL;
    size_t enclen = 0;
    if (wbx2_encrypt(master, machine_id, plain, plainlen, &enc, &enclen) != 0) {
        fprintf(stderr, "  [FAIL] %s: WBX2 加密失败\n", path);
        free(plain);
        n_failed++;
        return -1;
    }
    free(plain);

    if (dry_run) {
        printf("  [DRY ] %s: 可迁移 (%zu -> %zu 字节)\n", path, inlen, enclen);
        free(enc);
        n_migrated++;
        return 0;
    }

    /* 先备份，再原子替换；替换失败则回滚 */
    char bak[4096];
    if (snprintf(bak, sizeof(bak), "%s.wbx1.bak", path) >= (int)sizeof(bak)) {
        fprintf(stderr, "  [FAIL] %s: 路径过长\n", path);
        free(enc);
        n_failed++;
        return -1;
    }

    if (is_wbx1) {
        unsigned char *orig = NULL;
        size_t origlen = 0;
        if (read_file(path, &orig, &origlen) != 0 ||
            write_atomic(bak, orig, origlen, 0600) != 0) {
            free(orig);
            fprintf(stderr, "  [FAIL] %s: 备份失败，已中止（原文件未改动）\n", path);
            free(enc);
            n_failed++;
            return -1;
        }
        free(orig);
    }

    if (write_atomic(path, enc, enclen, 0600) != 0) {
        fprintf(stderr, "  [FAIL] %s: 写入失败\n", path);
        free(enc);
        n_failed++;
        return -1;
    }
    free(enc);

    printf("  [ OK ] %s: WBX1 -> WBX2%s\n", path, is_wbx1 ? "" : "（明文加密）");
    n_migrated++;
    return 0;
}

/* ---------------- 目录遍历 ---------------- */

static int walk_dir(const char *dir, const unsigned char *master,
                    const char *machine_id, int dry_run, int encrypt_plain) {
    DIR *d = opendir(dir);
    if (!d) {
        fprintf(stderr, "  [FAIL] 无法打开目录 %s: %s\n", dir, strerror(errno));
        n_failed++;
        return -1;
    }

    struct dirent *ent;
    while ((ent = readdir(d)) != NULL) {
        if (strcmp(ent->d_name, ".") == 0 || strcmp(ent->d_name, "..") == 0) continue;

        char path[4096];
        if (snprintf(path, sizeof(path), "%s/%s", dir, ent->d_name) >= (int)sizeof(path)) {
            continue;
        }

        struct stat st;
        if (lstat(path, &st) != 0) continue;

        if (S_ISDIR(st.st_mode)) {
            walk_dir(path, master, machine_id, dry_run, encrypt_plain);
            continue;
        }
        if (!S_ISREG(st.st_mode)) continue;
        /* 备份文件不再处理，避免二次迁移 */
        size_t plen = strlen(path);
        if (plen > 10 && strcmp(path + plen - 10, ".wbx1.bak") == 0) continue;

        migrate_file(path, master, machine_id, dry_run, encrypt_plain);
    }
    closedir(d);
    return 0;
}

/* ---------------- main ---------------- */

int main(int argc, char **argv) {
    const char *keypath = NULL;
    const char *scan = NULL;
    const char *files[256];
    int nfiles = 0;
    int dry_run = 0, encrypt_plain = 0;

    for (int i = 1; i < argc; i++) {
        if (strcmp(argv[i], "--key") == 0 && i + 1 < argc) {
            keypath = argv[++i];
        } else if (strcmp(argv[i], "--scan") == 0 && i + 1 < argc) {
            scan = argv[++i];
        } else if (strcmp(argv[i], "--dry-run") == 0) {
            dry_run = 1;
        } else if (strcmp(argv[i], "--encrypt-plain") == 0) {
            encrypt_plain = 1;
        } else if (strncmp(argv[i], "--", 2) == 0) {
            fprintf(stderr, "未知选项: %s\n", argv[i]);
            return 2;
        } else {
            if (nfiles >= (int)(sizeof(files) / sizeof(files[0]))) {
                fprintf(stderr, "文件数量过多\n");
                return 2;
            }
            files[nfiles++] = argv[i];
        }
    }

    if (!keypath || (!scan && nfiles == 0)) {
        fprintf(stderr,
            "usage: %s --key <wbx.key> --scan <dir> [--dry-run] [--encrypt-plain]\n"
            "       %s --key <wbx.key> <file> [<file>...]\n",
            argv[0], argv[0]);
        return 2;
    }

    unsigned char master[MASTER_LEN];
    FILE *kf = fopen(keypath, "rb");
    if (!kf) {
        fprintf(stderr, "无法打开新密钥 %s: %s\n", keypath, strerror(errno));
        fprintf(stderr, "请先执行：whitebox_sm4 --keygen %s\n", keypath);
        return 3;
    }
    size_t got = fread(master, 1, MASTER_LEN, kf);
    int extra = fgetc(kf);
    fclose(kf);
    if (got != MASTER_LEN || extra != EOF) {
        fprintf(stderr, "新密钥 %s 长度非法（应为 %d 字节）\n", keypath, MASTER_LEN);
        return 3;
    }

    char machine_id[256];
    if (read_machine_id(machine_id, sizeof(machine_id)) != 0) {
        fprintf(stderr, "无法读取机器标识，拒绝迁移\n");
        return 3;
    }

    printf("WBX1 -> WBX2 迁移%s\n", dry_run ? "（预演，不写盘）" : "");
    printf("新密钥：%s\n扫描目标：%s\n\n", keypath, scan ? scan : "(逐个文件)");

    if (scan) {
        walk_dir(scan, master, machine_id, dry_run, encrypt_plain);
    } else {
        for (int i = 0; i < nfiles; i++) {
            migrate_file(files[i], master, machine_id, dry_run, encrypt_plain);
        }
    }

    printf("\n----------------------------------------\n");
    printf("已迁移：%d\n已是 WBX2（跳过）：%d\n疑似明文（跳过）：%d\n失败：%d\n",
           n_migrated, n_skipped_wbx2, n_plain, n_failed);
    if (n_failed > 0) {
        printf("存在失败项，请检查后重跑（已成功的文件不会重复处理）。\n");
    }
    if (!dry_run && n_migrated > 0) {
        printf("\n★ 迁移完成后请立即删除：\n");
        printf("   - 本工具 wbx_migrate 及其源码\n");
        printf("   - 确认服务可正常启动后，再删除 *.wbx1.bak 备份\n");
    }
    return n_failed > 0 ? 1 : 0;
}
