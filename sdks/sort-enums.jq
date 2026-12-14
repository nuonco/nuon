# swag collects enum constants in a different file order on every run, so the same API
# produces a different spec each time. Sorting keeps the SDK stamp stable.
walk(
  if type == "object" and (.enum | type) == "array" and (.enum | all(type == "string")) then
    . as $o
    | ([range(0; $o.enum | length)] | sort_by($o.enum[.])) as $idx
    | .enum = [$idx[] | $o.enum[.]]
    | if ($o["x-enum-varnames"] | type) == "array" then .["x-enum-varnames"] = [$idx[] | $o["x-enum-varnames"][.]] else . end
    | if ($o["x-enum-descriptions"] | type) == "array" then .["x-enum-descriptions"] = [$idx[] | $o["x-enum-descriptions"][.]] else . end
  else
    .
  end
)
