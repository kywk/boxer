local function shape(n)
  local call = n.type == "call"
  if call ~= (type(n.service) == "string") or call == (type(n.jq) == "string") then
    return nil, "call requires only service, jq requires only jq"
  end
  return true
end

return {
  name = "b1",
  fields = {
    {config = {type="record", fields={
      {nodes = {type="array", required=true, len_min=1, elements={
        type="record", custom_validator=shape, fields={
          {id={type="string", required=true}},
          {type={type="string", required=true, one_of={"call","jq"}}},
          {service={type="string"}},
          {inputs={type="map",keys={type="string"},values={type="string"}}},
          {jq={type="string"}},
        }
      }}}
    }}}
  }
}
