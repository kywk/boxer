-- 僅限固定測資。jv ABI 必須與容器內 libjq 一致。
local ffi = require "ffi"
ffi.cdef[[
typedef struct { unsigned char kind_flags, pad; unsigned short offset;
  int size; union { void *ptr; double number; } u; } jv;
typedef struct jq_state jq_state;
jq_state *jq_init(void);
int jq_compile(jq_state *, const char *);
void jq_start(jq_state *, jv, int);
jv jq_next(jq_state *);
void jq_teardown(jq_state **);
jv jv_parse(const char *);
int jv_get_kind(jv);
int jv_invalid_has_msg(jv);
jv jv_dump_string(jv,int);
const char *jv_string_value(jv);
void jv_free(jv);
]]
local lib=ffi.load("/usr/local/kong/lib/libjq.so.1")

-- Kong Gateway 3.10.0.0 jv ABI. Caller supplies only the built-in B2 filter.
return function(program, raw)
  local state = ffi.new("jq_state *[1]", lib.jq_init())
  if state[0] == nil then return end
  local result
  if lib.jq_compile(state[0], program) == 1 then
    local input = lib.jv_parse(raw)
    if lib.jv_get_kind(input) == 0 then
      lib.jv_free(input)
    else
      lib.jq_start(state[0], input, 0)
      local first = lib.jq_next(state[0])
      if lib.jv_get_kind(first) ~= 0 then
        local next_value = lib.jq_next(state[0])
        if lib.jv_get_kind(next_value) == 0 and lib.jv_invalid_has_msg(next_value) == 0 then
          local encoded = lib.jv_dump_string(first, 0)
          result = ffi.string(lib.jv_string_value(encoded))
          lib.jv_free(encoded)
        else
          if lib.jv_get_kind(next_value) ~= 0 then lib.jv_free(next_value) end
          lib.jv_free(first)
        end
      else
        lib.jv_free(first)
      end
    end
  end
  lib.jq_teardown(state)
  return result
end
