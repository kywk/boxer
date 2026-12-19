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
local json=require "cjson"
local function run(program,input)
  local state=ffi.new("jq_state *[1]",lib.jq_init())
  assert(state[0]~=nil)
  local out={}
  if lib.jq_compile(state[0],program)==1 then
    lib.jq_start(state[0],lib.jv_parse(input),0)
    while true do
      local v=lib.jq_next(state[0])
      if lib.jv_get_kind(v)==0 then
        if lib.jv_invalid_has_msg(v)~=0 then out={"ERROR"} end
        break
      end
      if #out==2 then
        lib.jv_free(v)
        out={"LIMIT"}
        break
      end
      local s=lib.jv_dump_string(v,0)
      out[#out+1]=ffi.string(lib.jv_string_value(s))
      lib.jv_free(s)
    end
  else
    out={"COMPILE"}
  end
  lib.jq_teardown(state)
  return out
end
print(jit.version)
for _,case in ipairs(json.decode(io.open("/lab/cases.json"):read("*a"))) do
  local actual=run(case[2],case[3])
  print(case[1]," ",json.encode(actual)==json.encode(case[4]) and "PASS" or "DIFF",
        " n=",#actual," ",table.concat(actual," | "))
end
