#include <ctype.h>
#include <jq.h>
#include <locale.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <wchar.h>

void prepare(void);
void isolate(void);

enum { PROGRAM = 4096, LIMIT = 256 * 1024 };
enum { SYSTEM = 1, COMPILE, INPUT, EVAL, EXCESS };
enum mode { CHECK, SINGLE, FIRST, ARRAY };
static char program[PROGRAM + 1], body[LIMIT + 1], output[LIMIT];

static int utf8(const char *s, size_t n) {
    return !memchr(s, 0, n) && mbstowcs(NULL, s, 0) != (size_t)-1;
}

static int safe(const char *s) {
    static const char *const banned[] = {
        "import", "include", "module", "modulemeta", "env", "input", "inputs",
        "input_filename", "input_line_number", "debug", "stderr", "halt",
        "halt_error", "def", "recurse", "repeat", "until", "while"
    };
    if (strpbrk(s, "$#\\") || !s[strspn(s, " \t\r\n\v\f")]) return 0;
    const unsigned char *p = (const unsigned char *)s;
    while (*p) {
        if (!isalpha(*p) && *p != '_') { ++p; continue; }
        const unsigned char *start = p++;
        while (isalnum(*p) || *p == '_') ++p;
        size_t n = p - start;
        for (size_t i = 0; i < sizeof banned / sizeof *banned; ++i)
            if (strlen(banned[i]) == n && !memcmp(start, banned[i], n)) return 0;
    }
    return 1;
}

// libjq also accepts non-JSON numbers (NaN, Infinity, leading zeros).
// Validate unquoted tokens here and leave structure and escapes to jv.
static int tokens(const char *p) {
    const char *sep = " \t\r\n[]{}:,";
    while (*p) {
        if (strchr(sep, *p)) { ++p; continue; }
        if (*p == '"') {
            ++p;
            while (*p && *p != '"') {
                if (*p == '\\') ++p;
                if ((unsigned char)*p < 32) return 0;
                ++p;
            }
            if (!*p++) return 0;
            continue;
        }
        if (!strncmp(p, "null", 4) || !strncmp(p, "true", 4)) p += 4;
        else if (!strncmp(p, "false", 5)) p += 5;
        else {
            if (*p == '-') ++p;
            if (!isdigit((unsigned char)*p)) return 0;
            if (*p == '0') ++p;
            else p += strspn(p, "0123456789");
            if (*p == '.') {
                if (!isdigit((unsigned char)*++p)) return 0;
                p += strspn(p, "0123456789");
            }
            if (*p == 'e' || *p == 'E') {
                ++p;
                if (*p == '+' || *p == '-') ++p;
                if (!isdigit((unsigned char)*p)) return 0;
                p += strspn(p, "0123456789");
            }
        }
        if (*p && !strchr(sep, *p)) return 0;
    }
    return 1;
}

static int evaluate(jq_state *jq, enum mode mode, jv input) {
    jq_start(jq, input, 0);
    size_t used = 0, count = 0;
    for (;;) {
        jv value = jq_next(jq);
        if (!jv_is_valid(value)) {
            if (jv_invalid_has_msg(value) || jq_halted(jq)) return EVAL;
            break;
        }
        if (mode == SINGLE && count) return EVAL;
        if (++count > 64) return EXCESS;
        jv line = jv_dump_string(value, 0);
        if (jv_get_kind(line) != JV_KIND_STRING) return EVAL;
        size_t n = jv_string_length_bytes(jv_copy(line));
        // The array brackets and commas cost one more byte than the LF stream.
        if (used + n + 1 + (mode == ARRAY) > LIMIT) return EXCESS;
        memcpy(output + used, jv_string_value(line), n);
        used += n;
        output[used++] = '\n';
        jv_free(line);
        if (mode == FIRST) break;
    }
    if (!count && mode != ARRAY) return EVAL;
    for (size_t pos = 0; pos < used;) {
        ssize_t n = write(STDOUT_FILENO, output + pos, used - pos);
        if (n <= 0) return SYSTEM;
        pos += n;
    }
    return 0;
}

static size_t receive(char *buf, size_t capacity) {
    size_t used = 0;
    while (used < capacity) {
        ssize_t n = read(STDIN_FILENO, buf + used, capacity - used);
        if (n < 0) _exit(SYSTEM);
        if (!n) break;
        used += n;
    }
    return used;
}

static int run(int argc, char **argv) {
    prepare();
    if (argc != 7 || strcmp(argv[1], "--protocol") || strcmp(argv[2], "1") ||
        strcmp(argv[3], "--mode") || strcmp(argv[5], "--program-bytes") ||
        !*argv[6] || argv[6][strspn(argv[6], "0123456789")]) return INPUT;
    enum mode mode;
    if (!strcmp(argv[4], "check")) mode = CHECK;
    else if (!strcmp(argv[4], "single")) mode = SINGLE;
    else if (!strcmp(argv[4], "first")) mode = FIRST;
    else if (!strcmp(argv[4], "array")) mode = ARRAY;
    else return INPUT;
    unsigned long n = strtoul(argv[6], NULL, 10);
    if (n > PROGRAM) return EXCESS;
    if (!n || receive(program, n) != n) return INPUT;
    size_t len = receive(body, mode == CHECK ? 1 : sizeof body);
    if (mode == CHECK && len) return INPUT;
    if (len > LIMIT) return EXCESS;
    if (!setlocale(LC_CTYPE, "C.UTF-8")) return SYSTEM;
    isolate();
    if (!utf8(program, n)) return INPUT;
    if (!safe(program)) return COMPILE;
    jq_state *jq = jq_init();
    if (!jq) return SYSTEM;
    if (!jq_compile(jq, program)) return COMPILE;
    if (mode == CHECK) return 0;
    if (!utf8(body, len) || !tokens(body)) return INPUT;
    jv input = jv_parse_sized(body, len);
    if (!jv_is_valid(input)) return INPUT;
    return evaluate(jq, mode, input);
}

int main(int argc, char **argv) {
    // One request per process. Never flush library buffers on exit.
    _exit(run(argc, argv));
}
