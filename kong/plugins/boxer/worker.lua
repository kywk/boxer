-- Standalone LuaJIT process. No Kong modules or inherited configuration.
local ffi = require "ffi"
ffi.cdef[[
unsigned int alarm(unsigned int);
void *seccomp_init(unsigned int);
int seccomp_syscall_resolve_name(const char *);
int seccomp_rule_add(void *, unsigned int, int, unsigned int, ...);
int seccomp_load(void *);
typedef struct { unsigned char kind_flags, pad; unsigned short offset;
  int size; union { void *ptr; double number; } u; } boxer_jv;
typedef struct jq_state jq_state;
jq_state *jq_init(void);
int jq_compile(jq_state *, const char *);
void jq_start(jq_state *, boxer_jv, int);
boxer_jv jq_next(jq_state *);
boxer_jv jv_parse_sized(const char *,int);
int jv_get_kind(boxer_jv);
int jv_invalid_has_msg(boxer_jv);
boxer_jv jv_dump_string(boxer_jv,int);
int jv_string_length_bytes(boxer_jv);
boxer_jv jv_copy(boxer_jv);
const char *jv_string_value(boxer_jv);
void jv_free(boxer_jv);
]]
ffi.C.alarm(1)
local lib = ffi.load("/usr/local/kong/lib/libjq.so.1")
local sec = ffi.load("libseccomp.so.2")
local check = arg[1] == "check"
local program = assert(io.read(check and "*a" or tonumber(arg[1])))
local body = io.read("*a")
local flags = tonumber(arg[2])
local raw, join = arg[3] == "1", arg[4] == "1"

-- EPERM by default, including open/read/socket/exec. Only install after stdin.
local ctx = sec.seccomp_init(0x50001)
assert(ctx ~= nil)
for name in ("write close brk mmap munmap mremap mprotect madvise futex rt_sigreturn exit exit_group"):gmatch("%S+") do
  local nr = sec.seccomp_syscall_resolve_name(name)
  assert(nr >= 0 and sec.seccomp_rule_add(ctx, 0x7fff0000, nr, 0) == 0)
end
assert(sec.seccomp_load(ctx) == 0)

local state = lib.jq_init()
assert(state ~= nil)
if lib.jq_compile(state,program) ~= 1 then os.exit(2) end
if check then os.exit(0) end
local input = lib.jv_parse_sized(body,#body)
if lib.jv_get_kind(input) == 0 then os.exit(3) end
lib.jq_start(state,input,0)
local out, size = {}, 0
while true do
  local value = lib.jq_next(state)
  local kind = lib.jv_get_kind(value)
  if kind == 0 then
    if lib.jv_invalid_has_msg(value) ~= 0 then os.exit(4) end
    break
  end
  if #out >= 64 then os.exit(5) end
  if not (raw and kind == 5) then value = lib.jv_dump_string(value,flags) end
  local len = lib.jv_string_length_bytes(lib.jv_copy(value))
  size = size + len + (join and 0 or 1)
  if size > 262144 then os.exit(5) end
  out[#out+1] = ffi.string(lib.jv_string_value(value),len) .. (join and "" or "\n")
  lib.jv_free(value)
  if arg[5] == "first" then break end
end
-- Process exit owns the remaining native state. Emit only complete results.
assert(io.write(table.concat(out)))
assert(io.flush())
