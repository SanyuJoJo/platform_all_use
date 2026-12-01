/*
 * license_core.c -- License 鏍稿績绋嬪簭锛堢粺涓€鍏ュ彛锛?
 *
 * 鑱岃矗锛?
 *   浜у搧渚т笌绛惧彂渚ф墍鏈?License 瀵嗙爜杩愮畻鐨勫敮涓€鍏ュ彛銆?
 *   鍙仛瀛楄妭绾х鍚?楠岀锛屼笉瑙ｆ瀽銆佷笉搴忓垪鍖栦笟鍔?JSON銆?
 *
 * 涓轰粈涔堟槸涓€涓▼搴忚€屼笉鏄涓細
 *   - 绛惧悕涓庨獙绛惧繀椤诲叡鐢ㄥ悓涓€濂?SM2 瀹炵幇涓庡悓涓€濂?SM2 鐢ㄦ埛 ID 绾﹀畾锛?
 *     鍒嗘垚涓や釜浜岃繘鍒舵瀬鏄撳嚭鐜扳€濈鍙戠敤 A銆侀獙绛剧敤 B鈥滅殑婕傜Щ锛?
 *   - 鍚姩鏃跺仛涓€娆¤嚜妫€锛屾妸鈥濆瘑鐮佸簱涓嶅彲鐢ㄢ€滀粠鈥濇煇娆¤姹傚伓鍙戝け璐モ€?
 *     鎻愬墠鎴愨€濊繘绋嬫棤娉曞惎鍔ㄢ€滐紝鏁呴殰鏆撮湶寰楁洿鏃┿€?
 *
 * 鏉冨▉鍘熷垯锛?
 *   Go 渚у彧璐熻矗浜у嚭 canonical 瀛楄妭锛涙湰绋嬪簭鍙礋璐ｅ杩欎簺瀛楄妭鍋?SM2-SM3 绛惧悕/楠岀銆?
 *   鍙屾柟閮戒笉閲嶅瀹炵幇瀵规柟鐨勮亴璐ｏ紝瑙勯伩涓や晶瑙勮寖涓嶄竴鑷村鑷寸殑鍋跺彂楠岀澶辫触銆?
 *
 * 鐢ㄦ硶锛堟部鐢ㄩ」鐩棦鏈?--key/--in/--out 椋庢牸锛夛細
 *   license_core sign     --key <priv.pem> --in <payload|-> --out <sig.bin> [--id <hex>]
 *   license_core verify   --pub <pub.pem>  --in <payload|-> --sig <sig.bin> [--id <hex>]
 *   license_core keygen   --out <priv.pem> [--pub-out <pub.pem>]
 *   license_core selftest
 *
 * 閫€鍑虹爜锛堜笌 sm2_decrypt_helper 璇箟涓€鑷达級锛?
 *   0 鎴愬姛/楠岀閫氳繃
 *   1 鍙傛暟閿欒
 *   2 瀵嗛挜鍔犺浇澶辫触
 *   3 绛惧悕鏍煎紡鎴栭暱搴︽棤鏁?
 *   4 鏂囦欢 IO 澶辫触
 *   5 楠岀鏈€氳繃
 *   9 瀵嗙爜搴撹皟鐢ㄥけ璐?
 */

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>

#include <openssl/err.h>
#include <openssl/evp.h>
#include <openssl/pem.h>

#define MAX_INPUT_BYTES (1024 * 1024)
#define MAX_SIGNATURE_BYTES 1024
#define PROGRAM "license_core"

static void usage(FILE *fp) {
    fprintf(fp,
        "Usage:\n"
        "  %s sign     --key <priv.pem> --in <payload|-> --out <sig.bin> [--id <hex>]\n"
        "  %s verify   --pub <pub.pem>  --in <payload|-> --sig <sig.bin> [--id <hex>]\n"
        "  %s keygen   --out <priv.pem> [--pub-out <pub.pem>]\n"
        "  %s selftest\n",
        PROGRAM, PROGRAM, PROGRAM, PROGRAM);
}

static void perr(const char *stage) {
    fprintf(stderr, "%s: %s failed\n", PROGRAM, stage);
    ERR_print_errors_fp(stderr);
}

/* opt_value 鍙栧嚭 --name value 褰㈠紡鐨勯€夐」鍊笺€?*/
static const char *opt_value(int argc, char **argv, const char *name) {
    for (int i = 0; i + 1 < argc; i++) {
        if (strcmp(argv[i], name) == 0) {
            return argv[i + 1];
        }
    }
    return NULL;
}

/* -------------------------------------------------------------------------
 * IO
 * ----------------------------------------------------------------------- */

/* read_all 璇诲彇鏁翠釜鏂囦欢銆俻ath 涓?NULL 鎴?- 鎴?stdin 鏃惰鏍囧噯杈撳叆銆?
 * 鎴愬姛杩斿洖 0锛?out 鐢辫皟鐢ㄦ柟 free锛涘け璐ヨ繑鍥為€€鍑虹爜銆?*/
static int read_all(const char *path, unsigned char **out, size_t *out_len) {
    FILE *fp = NULL;
    int is_stdin = (path == NULL) ||
                   (strcmp(path, "-") == 0) ||
                   (strcmp(path, "stdin") == 0);

    if (is_stdin) {
        fp = stdin;
    } else {
        fp = fopen(path, "rb");
        if (!fp) {
            fprintf(stderr, "%s: cannot open %s: %s\n",
                    PROGRAM, path, strerror(errno));
            return 4;
        }
    }

    size_t cap = 4096;
    size_t len = 0;
    unsigned char *data = malloc(cap);
    if (!data) {
        if (!is_stdin) {
            fclose(fp);
        }
        return 4;
    }

    for (;;) {
        if (len == cap) {
            if (cap >= (size_t)MAX_INPUT_BYTES) {
                fprintf(stderr, "%s: input too large (> %d)\n",
                        PROGRAM, MAX_INPUT_BYTES);
                free(data);
                if (!is_stdin) {
                    fclose(fp);
                }
                return 4;
            }
            cap *= 2;
            unsigned char *tmp = realloc(data, cap);
            if (!tmp) {
                free(data);
                if (!is_stdin) {
                    fclose(fp);
                }
                return 4;
            }
            data = tmp;
        }

        size_t got = fread(data + len, 1, cap - len, fp);
        len += got;
        if (got == 0) {
            if (ferror(fp)) {
                fprintf(stderr, "%s: read error on %s\n", PROGRAM,
                        is_stdin ? "stdin" : path);
                free(data);
                if (!is_stdin) {
                    fclose(fp);
                }
                return 4;
            }
            break;
        }
    }

    if (!is_stdin) {
        fclose(fp);
    }
    *out = data;
    *out_len = len;
    return 0;
}

static int write_all(const char *path, const unsigned char *buf, size_t len) {
    FILE *fp = fopen(path, "wb");
    if (!fp) {
        fprintf(stderr, "%s: cannot write %s: %s\n",
                PROGRAM, path, strerror(errno));
        return 4;
    }
    size_t wrote = fwrite(buf, 1, len, fp);
    int ok = (wrote == len);
    if (fclose(fp) != 0) {
        ok = 0;
    }
    if (!ok) {
        fprintf(stderr, "%s: write failed on %s\n", PROGRAM, path);
        return 4;
    }
    return 0;
}

/* -------------------------------------------------------------------------
 * 瀵嗛挜
 * ----------------------------------------------------------------------- */

static EVP_PKEY *load_priv(const char *path) {
    FILE *fp = fopen(path, "rb");
    if (!fp) {
        fprintf(stderr, "%s: cannot open private key %s: %s\n",
                PROGRAM, path, strerror(errno));
        return NULL;
    }
    EVP_PKEY *pkey = PEM_read_PrivateKey(fp, NULL, NULL, NULL);
    fclose(fp);
    if (!pkey) {
        perr("PEM_read_PrivateKey");
    }
    return pkey;
}

static EVP_PKEY *load_pub(const char *path) {
    FILE *fp = fopen(path, "rb");
    if (!fp) {
        fprintf(stderr, "%s: cannot open public key %s: %s\n",
                PROGRAM, path, strerror(errno));
        return NULL;
    }
    EVP_PKEY *pkey = PEM_read_PUBKEY(fp, NULL, NULL, NULL);
    fclose(fp);
    if (!pkey) {
        perr("PEM_read_PUBKEY");
    }
    return pkey;
}

/* apply_id 璁剧疆 SM2 鐢ㄦ埛 ID锛沬d_hex 涓虹┖鍒欐部鐢ㄩ摐閿侀粯璁ゅ€笺€?*/
static int apply_id(EVP_MD_CTX *mctx, const char *id_hex) {
    if (id_hex == NULL || id_hex[0] == '\0') {
        return 1;
    }

    EVP_PKEY_CTX *pctx = EVP_MD_CTX_pkey_ctx(mctx);
    if (pctx == NULL) {
        return 0;
    }

    size_t hexlen = strlen(id_hex);
    if (hexlen % 2 != 0 || hexlen > 8192) {
        fprintf(stderr, "%s: --id must be even-length hex\n", PROGRAM);
        return 0;
    }

    size_t n = hexlen / 2;
    unsigned char *id = malloc(n);
    if (!id) {
        return 0;
    }
    for (size_t i = 0; i < n; i++) {
        unsigned int b = 0;
        if (sscanf(id_hex + i * 2, "%2x", &b) != 1) {
            free(id);
            fprintf(stderr, "%s: --id is not valid hex\n", PROGRAM);
            return 0;
        }
        id[i] = (unsigned char)b;
    }

    int ok = EVP_PKEY_CTX_set1_id(pctx, id, (int)n);
    free(id);
    return ok > 0;
}

/* -------------------------------------------------------------------------
 * 绛惧悕 / 楠岀
 * ----------------------------------------------------------------------- */

/* sign_bytes 瀵?data 鍋?SM2-SM3 绛惧悕锛岃繑鍥?malloc 鐨?DER 绛惧悕銆?*/
static int sign_bytes(const char *key_path, const char *id_hex,
                      const unsigned char *data, size_t len,
                      unsigned char **out, size_t *outlen) {
    EVP_PKEY *pkey = load_priv(key_path);
    if (!pkey) {
        return 2;
    }

    int rc = 9;
    EVP_MD_CTX *mctx = EVP_MD_CTX_new();
    if (!mctx) {
        EVP_PKEY_free(pkey);
        return 9;
    }

    size_t siglen = 0;
    unsigned char *sig = NULL;

    if (EVP_DigestSignInit(mctx, NULL, EVP_sm3(), NULL, pkey) != 1) {
        perr("EVP_DigestSignInit");
        goto done;
    }
    if (!apply_id(mctx, id_hex)) {
        rc = 1;
        goto done;
    }
    if (EVP_DigestSign(mctx, NULL, &siglen, data, len) != 1) {
        perr("EVP_DigestSign(len)");
        goto done;
    }
    if (siglen == 0 || siglen > MAX_SIGNATURE_BYTES) {
        fprintf(stderr, "%s: unexpected signature length %zu\n",
                PROGRAM, siglen);
        rc = 3;
        goto done;
    }

    sig = malloc(siglen);
    if (!sig) {
        goto done;
    }
    if (EVP_DigestSign(mctx, sig, &siglen, data, len) != 1) {
        perr("EVP_DigestSign(sign)");
        goto done;
    }

    *out = sig;
    *outlen = siglen;
    sig = NULL;
    rc = 0;

done:
    free(sig);
    EVP_MD_CTX_free(mctx);
    EVP_PKEY_free(pkey);
    return rc;
}

/* verify_bytes 鐢ㄥ叕閽ユ牎楠?data 鐨勭鍚嶃€? 閫氳繃銆? 涓嶉€氳繃銆佸叾瀹冧负閿欒銆?*/
static int verify_bytes(const char *pub_path, const char *id_hex,
                        const unsigned char *data, size_t len,
                        const unsigned char *sig, size_t siglen) {
    EVP_PKEY *pkey = load_pub(pub_path);
    if (!pkey) {
        return 2;
    }

    int rc = 9;
    EVP_MD_CTX *mctx = EVP_MD_CTX_new();
    if (!mctx) {
        EVP_PKEY_free(pkey);
        return 9;
    }

    if (EVP_DigestVerifyInit(mctx, NULL, EVP_sm3(), NULL, pkey) != 1) {
        perr("EVP_DigestVerifyInit");
        goto done;
    }
    if (!apply_id(mctx, id_hex)) {
        rc = 1;
        goto done;
    }

    {
        int ret = EVP_DigestVerify(mctx, sig, siglen, data, len);
        if (ret == 1) {
            rc = 0;
        } else if (ret == 0) {
            rc = 5;
        } else {
            perr("EVP_DigestVerify");
        }
    }

done:
    EVP_MD_CTX_free(mctx);
    EVP_PKEY_free(pkey);
    return rc;
}

/* keygen 鐢熸垚 SM2 瀵嗛挜瀵瑰苟钀界洏锛堢閽ユ潈闄?0600锛夈€?*/
static int keygen(const char *priv_path, const char *pub_path) {
    int rc = 9;
    EVP_PKEY *pkey = NULL;

    EVP_PKEY_CTX *ctx = EVP_PKEY_CTX_new_id(EVP_PKEY_SM2, NULL);
    if (!ctx) {
        perr("EVP_PKEY_CTX_new_id");
        return 9;
    }

    if (EVP_PKEY_keygen_init(ctx) != 1) {
        perr("EVP_PKEY_keygen_init");
        goto out_ctx;
    }
    if (EVP_PKEY_keygen(ctx, &pkey) != 1) {
        perr("EVP_PKEY_keygen");
        goto out_ctx;
    }

    {
        FILE *fp = fopen(priv_path, "wb");
        if (!fp) {
            fprintf(stderr, "%s: cannot write %s: %s\n",
                    PROGRAM, priv_path, strerror(errno));
            rc = 4;
            goto out_key;
        }
        if (PEM_write_PrivateKey(fp, pkey, NULL, NULL, 0, NULL, NULL) != 1) {
            perr("PEM_write_PrivateKey");
            fclose(fp);
            goto out_key;
        }
        fclose(fp);
        chmod(priv_path, 0600);
    }

    if (pub_path != NULL) {
        FILE *fp = fopen(pub_path, "wb");
        if (!fp) {
            fprintf(stderr, "%s: cannot write %s: %s\n",
                    PROGRAM, pub_path, strerror(errno));
            rc = 4;
            goto out_key;
        }
        if (PEM_write_PUBKEY(fp, pkey) != 1) {
            perr("PEM_write_PUBKEY");
            fclose(fp);
            goto out_key;
        }
        fclose(fp);
    }

    rc = 0;

out_key:
    EVP_PKEY_free(pkey);
out_ctx:
    EVP_PKEY_CTX_free(ctx);
    return rc;
}

/* -------------------------------------------------------------------------
 * selftest
 * ----------------------------------------------------------------------- */

/* selftest 鍦ㄥ唴瀛橀噷璺戜竴娆＄鍚嶃€侀獙绛句笌绡℃敼鎷掔粷锛屼笉浜х敓浠讳綍鏂囦欢銆?
 * 鐢ㄤ簬瀹夎鏍￠獙涓庡惎鍔ㄦ帰娲伙細澶辫触鍗宠鏄庡瘑鐮佸簳搴т笉鍙敤銆?*/
static int selftest(void) {
    static const char *sample =
        "{\n\"license_key\":\"SELFTEST\",\n\"license_type\":\"trial\",\n\"max_users\":1\n}";

    int rc = 9;
    EVP_PKEY *pkey = NULL;
    EVP_PKEY_CTX *ctx = NULL;
    unsigned char *sig = NULL;
    size_t siglen = 0;
    EVP_MD_CTX *m = NULL;

    ctx = EVP_PKEY_CTX_new_id(EVP_PKEY_SM2, NULL);
    if (!ctx || EVP_PKEY_keygen_init(ctx) != 1 ||
        EVP_PKEY_keygen(ctx, &pkey) != 1) {
        perr("selftest keygen");
        goto done;
    }

    m = EVP_MD_CTX_new();
    if (!m) {
        goto done;
    }
    if (EVP_DigestSignInit(m, NULL, EVP_sm3(), NULL, pkey) != 1 ||
        EVP_DigestSign(m, NULL, &siglen,
                       (const unsigned char *)sample, strlen(sample)) != 1) {
        perr("selftest DigestSign");
        goto done;
    }
    sig = malloc(siglen);
    if (!sig) {
        goto done;
    }
    if (EVP_DigestSign(m, sig, &siglen,
                       (const unsigned char *)sample, strlen(sample)) != 1) {
        perr("selftest DigestSign(sign)");
        goto done;
    }
    EVP_MD_CTX_free(m);
    m = EVP_MD_CTX_new();
    if (!m) {
        goto done;
    }

    if (EVP_DigestVerifyInit(m, NULL, EVP_sm3(), NULL, pkey) != 1 ||
        EVP_DigestVerify(m, sig, siglen,
                         (const unsigned char *)sample, strlen(sample)) != 1) {
        perr("selftest DigestVerify");
        goto done;
    }

    {
        size_t n = strlen(sample);
        unsigned char *bad = malloc(n);
        if (!bad) {
            goto done;
        }
        memcpy(bad, sample, n);
        bad[0] ^= 0x01;
        int tampered = EVP_DigestVerify(m, sig, siglen, bad, n);
        free(bad);
        if (tampered == 1) {
            fprintf(stderr, "%s: selftest FAILED: tampered data accepted\n", PROGRAM);
            goto done;
        }
    }

    printf("%s: selftest OK (SM2-SM3 sign/verify, tamper rejected, sig %zu bytes)\n",
           PROGRAM, siglen);
    rc = 0;

done:
    if (m) {
        EVP_MD_CTX_free(m);
    }
    free(sig);
    EVP_PKEY_free(pkey);
    EVP_PKEY_CTX_free(ctx);
    return rc;
}

/* -------------------------------------------------------------------------
 * main
 * ----------------------------------------------------------------------- */

int main(int argc, char **argv) {
    if (argc < 2) {
        usage(stderr);
        return 1;
    }

    const char *cmd = argv[1];
    if (strcmp(cmd, "-h") == 0 || strcmp(cmd, "--help") == 0) {
        usage(stdout);
        return 0;
    }

    const char *key    = opt_value(argc, argv, "--key");
    const char *pub    = opt_value(argc, argv, "--pub");
    const char *in     = opt_value(argc, argv, "--in");
    const char *out    = opt_value(argc, argv, "--out");
    const char *pubout = opt_value(argc, argv, "--pub-out");
    const char *sig    = opt_value(argc, argv, "--sig");
    const char *id     = opt_value(argc, argv, "--id");

    if (strcmp(cmd, "selftest") == 0) {
        return selftest();
    }

    if (strcmp(cmd, "keygen") == 0) {
        if (!out) {
            usage(stderr);
            return 1;
        }
        return keygen(out, pubout);
    }

    if (strcmp(cmd, "sign") == 0) {
        if (!key || !in || !out) {
            usage(stderr);
            return 1;
        }
        unsigned char *data = NULL;
        size_t len = 0;
        int rc = read_all(in, &data, &len);
        if (rc != 0) {
            return rc;
        }

        unsigned char *s = NULL;
        size_t slen = 0;
        rc = sign_bytes(key, id, data, len, &s, &slen);
        if (rc == 0) {
            rc = write_all(out, s, slen);
        }
        free(s);
        free(data);
        return rc;
    }

    if (strcmp(cmd, "verify") == 0) {
        if (!pub || !in || !sig) {
            usage(stderr);
            return 1;
        }
        unsigned char *data = NULL;
        size_t len = 0;
        int rc = read_all(in, &data, &len);
        if (rc != 0) {
            return rc;
        }

        unsigned char *s = NULL;
        size_t slen = 0;
        rc = read_all(sig, &s, &slen);
        if (rc == 0) {
            rc = verify_bytes(pub, id, data, len, s, slen);
        }
        if (rc == 5) {
            fprintf(stderr, "%s: signature verification FAILED\n", PROGRAM);
        }
        free(s);
        free(data);
        return rc;
    }

    fprintf(stderr, "%s: unknown command: %s\n", PROGRAM, cmd);
    usage(stderr);
    return 1;
}