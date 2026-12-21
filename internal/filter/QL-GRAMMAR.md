# Query language grammar, `ql:1` (printer extension, F07 8.4.5a)

The query language package is `internal/filter` (files `service_ql_*.go`). This is the full EBNF of the additions; the base grammar is F07 8.4.1.
No new character or token: only words, `.`, `:`, `(` and `)`. Every new spelling was a parse error before, so no existing text changes meaning.

```ebnf
field_term   = field , [ "." , modifier ] , op , value_list                       (* as 8.4.1 *)
             | field , "." , verb_cmp , ":" , cmp_args                              (* direct comparator, no sugar *)
             | field , [ "." , quant ] , ":" , group_opt                            (* nested filter, may be empty *)
             | field , ".with" , ":" , with_group ;
modifier     = "contains" | "rcontains" | "icontains" | "starts" | "ends" | "eqi" ;
verb_cmp     = "eq" | "neq" | "in" | "nin" ;
cmp_args     = value_list                       (* eq, neq: exactly one value; in, nin: one or more *)
             | "(" , ")" ;                      (* in, nin only: the empty list *)
group_opt    = "(" , ws , [ or_expr , ws ] , ")" ;          (* "()" is an error as a bare primary, in or_expr or after a non-field *)
with_group   = "(" , ws , member , { ws1 , member } , ws , ")" ;   (* at least one member; two or more are printed *)
member       = "." , verb_cmp , ":" , cmp_args
             | "." , "null" , ":" , bool_kw
             | "." , quant , ":" , group_opt
             | unary_field_term ;                 (* a term on a field of the related entity, as in "f:( ... )" *)
bool_kw      = "true" | "false" ;                 (* null:true = the relation is null; only valid inside with *)
```

Rules.
- `.rcontains:v` is `contains` verbatim. `.contains:v` keeps the 8.4.2 meaning (containsIgnoreCase on `ci_only` fields such as `title`). The printer writes `.rcontains` only where `.contains` would map to containsIgnoreCase (`-title.rcontains:x` is notContains; `-title.contains:x` is notContainsIgnoreCase).
- A verbatim comparator never routes through the field sugar: `assignee.eq:me` is `{"assignee":{"eq":"me"}}`, a literal `me`. Values may be quoted and contain commas. Any operator other than `:` after a verbatim comparator is `ql.bad_operator_for_type`. `f.in:(a)` is an error.
- `f.with:( ... )` writes one key object with several members. Members are ANDed, each counts as a term, the group counts as one nesting level and a quantifier member as one more. A member starting with `.` belongs to the key itself, any other member is a field of the related entity. A member may appear once. `with` with 0 members is `ql.empty_group`; with 1 member it parses as that member, and the printer never emits `with` for one member (it writes the direct form).
- The printer sorts members: comparators in alphabetical order of the name (`eq in neq nin null`), then quantifiers (alphabetical), then related-entity terms in registry order.
- `with` is reserved as a nested field name; no registry or related entity has a field `with` (test `TestQLNoNestedFieldNamedWith`).
- `f:()`, `f.some:()`, `f.none:()`, `f.every:()` are an empty relation object, and an empty `some`, `none`, `every` filter. `-f.some:()` is `none:{}`; `-f.every:()` and `-f.with:(...)` keep `ql.negation_unsupported` and are never printed. `()` as a bare primary, `a:() b` on a scalar or unknown key and `or ()` stay errors.
- Custom-field keys are NOT reserved. `cf.in` is resolved by the longest field match first, then as `cf.<key>` plus modifier.
- P1 holds for every valid filter whose text fits 8192 bytes, 50 terms and 6 levels (owner Option A). Above that the editor shows JSON only.
