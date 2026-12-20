# splint: nftables penalty filter - spec

Status: ready-for-agent

## Problem Statement

An operator running splint with the nftables driver cannot choose which
Penalty types the run enforces. Every Report compiles, and the driver
either applies its stance or declines it. An operator who wants to enforce
only immediate bans, or to ignore limit recommendations, has no flag for
it. Removing those Reports upstream would change bandage, and filtering
inside the driver after the merge would be subtly wrong: a tie between
`drop` and `reject` at one Target resolves to `drop`, so ignoring `drop`
would silently discard the surviving `reject` recommendation; an ignored
Penalty could also suppress a dimensionally combined limit or carve an
exception under a broader Ban rule. The operator needs a driver-owned
filter that takes effect before Reports are merged into Ban rules, with
intentional filtering clearly distinguished from a Report the compiler
could not use (skipped) and a Ban rule the driver cannot apply (declined).

## Solution

The nftables driver offers two mutually exclusive Penalty filter flags:
`--nft-enforce-penalties` (allowlist, default all five Penalty types) and
`--nft-ignore-penalties` (denylist, default none). Values are the report
contract's exact five Penalty names — `drop`, `reject`, `limit-pkt-rate`,
`limit-bandwidth`, `limit-req-rate` — accepted as comma lists or repeats
and validated at startup.

Ignoring takes effect before the merge. The selected driver's factory
supplies its normalized ignored-Penalty set to the compile policy, and the
compiler removes ignored Reports as if they did not exist. Ignored
recommendations therefore cannot win specificity ties, suppress combined
limits, or carve exceptions under a broader Ban rule. The driver still
applies or declines every surviving Ban rule exactly as stated.

The no-flag default is unchanged: all five Penalty types compile, and the
nftables driver still declines `limit-req-rate` loudly. An explicit
allowlist names candidate Penalty types reaching the driver, so
`limit-req-rate` is accepted there and still declined; naming all five is
equivalent to omitting the flag. Ignoring all five is valid and compiles
to the same empty ruleset an empty report document already produces.

Three outcomes stay distinct: **skipped** (invalid Report or fully
excluded Target, existing warning and count), **ignored** (valid Report
removed by the Penalty filter, counted in the compile summary and logged
per record only at debug level), and **declined** (surviving Ban rule the
driver cannot apply, existing warning and count). The `--dry-run` compiled
JSON omits ignored Reports and adds no plan lines, because the driver
never sees them.

## User Stories

1. As a splint operator, I want `--nft-ignore-penalties` to omit selected
   Penalty types from enforcement, so that I can decline a class of
   recommendations without changing bandage.
2. As a splint operator, I want `--nft-enforce-penalties` to allowlist the
   Penalty types I want considered, so that only those recommendations
   compile.
3. As a splint operator, I want both flags to accept the report contract's
   exact five Penalty names, so that Reports, dry-run output and flags use
   one vocabulary.
4. As a splint operator, I want comma lists and repeatable flags, so that
   both common command-line styles work.
5. As a splint operator, I want the two flags refused together at startup,
   so that an inconsistent filter fails loudly instead of silently
   choosing one meaning.
6. As a splint operator, I want unknown or empty Penalty values refused at
   startup with the flag name and offending value, so that typos fail
   before enforcement.
7. As a splint operator, I want duplicate values deduplicated silently, so
   that repeated entries in a list are harmless.
8. As a splint operator, I want both flags grouped under the nftables
   driver, so that `--help` shows at a glance which settings belong to the
   enforcing surface.
9. As a splint operator, I want setting a penalty-filter flag while a
   different firewall driver is selected refused, so that a mistyped
   combination cannot silently not apply.
10. As a splint operator, I want omitting both flags to behave exactly as
    before, so that existing deployments, enforcement and ruleset hashes
    are unchanged.
11. As a splint operator, I want ignored Penalties excluded before the
    merge, so that an ignored recommendation neither suppresses another
    recommendation at a specificity tie nor carves an exception under a
    broader Ban rule.
12. As a splint operator, I want an ignored Penalty recommendation to have
    no effect on merge precedence, so that a surviving narrower or stronger
    recommendation still enforces as if the ignored Report were absent.
13. As a splint operator, I want ignored limit recommendations not to
    suppress dimensionally combined limits at one Target, so that no
    surviving dimension is lost to a recommendation I chose to ignore.
14. As a splint operator, I want ignored Reports absent from the compiled
    Ban rules JSON and from the driver's plan, so that the output reflects
    only what will actually be considered for enforcement.
15. As a splint operator, I want a malformed Report to remain skipped and
    warned even when its Penalty is ignored, so that document corruption
    stays loud.
16. As a splint operator, I want a fully excluded Target whose Penalty is
    ignored to count as ignored rather than skipped, so that validation,
    filtering and exclusion have a predictable classification order.
17. As a splint operator, I want `limit-req-rate` accepted in an explicit
    enforcement allowlist and still declined by the nftables driver, so
    that naming all five Penalties describes the same run as the default.
18. As a splint operator, I want ignoring all five Penalty types to be
    valid and produce an empty ruleset, so that I can state that policy
    explicitly.
19. As a splint operator, I want the compile summary to always report an
    ignored count, so that intentional filtering is visible even when the
    count is zero.
20. As a splint operator, I want each ignored Report logged only at debug
    level with its rule, Target and Penalty, so that I can audit filtering
    without info-level warning spam.
21. As a splint operator, I want existing skipped-Report warnings and
    declined-feature warnings to keep their meaning, so that lost
    enforcement stays distinguishable from deliberate filtering.
22. As a splint operator, I want `--dry-run` to print only post-filter
    compiled Ban rules while its stderr carries the summary and debug
    lines, so that I can audit the exact enforcement result before
    deploying.
23. As a splint operator, I want a change to the Penalty filter reflected
    in the effective rules and ruleset hash only when the effective rules
    change, so that skip-if-unchanged keeps working without churn.
24. As a splint operator, I want the received `limit-req-rate` decline to
    keep its current per-cycle warning and count, so that the driver's
    lost enforcement remains visible unless I choose to ignore it.
25. As a splint operator, I want an explicit enforcement allowlist naming
    all five Penalty types to be accepted rather than rejected, so that
    the allowlist has no special case against the default.
26. As a rule author, I want bandage and the report contract unchanged, so
    that the advisory Penalty semantics and my rules keep working as
    before.
27. As a splint maintainer, I want the ignored-Penalty set owned by the
    compile policy and fed by the selected factory through the firewall
    seam, so that merge semantics stay in the domain and the engine still
    imports no driver.
28. As a splint maintainer, I want the nftables factory to own only the
    flag parsing, validation and allowlist-to-ignore-set conversion, so
    that another enforcement surface can define its own filter flags
    later without change to the merge.
29. As a documentation reader, I want operator documentation and usage
    text to cover both flags, the pre-merge semantics, the three outcome
    words and updated log examples, so that ignored, skipped and declined
    are unambiguous.
30. As a documentation reader, I want the Penalty filter recorded in the
    glossary and an ADR, so that the deliberate departure from post-merge
    driver skipping does not look accidental.

## Implementation Decisions

- **Flag ownership and grammar**: the nftables driver's factory binds
  `--nft-enforce-penalties` and `--nft-ignore-penalties` as string-slice
  flags (comma lists or repeats). Values are strict lowercase exact Penalty
  names from the closed five-value vocabulary. Duplicates deduplicate
  silently after parsing. Unknown or empty values fail startup validation
  naming the flag and offending value. Setting both flags non-empty fails
  startup validation naming both flags. Both are refused as belonging to
  an unselected driver by the existing registry ownership rule.
- **Default and conversion**: the enforcement flag has an empty bound
  default; omitting it means all five Penalty types are candidates. An
  explicit allowlist converts to its complement as the ignore set. An
  ignored set of all five is valid. Explicitly naming all five is
  equivalent to omitting the flag. `limit-req-rate` is a valid allowlist
  candidate and the driver still declines matching Ban rules with the
  existing reason.
- **Compile policy**: `domain.Policy` gains an ignored-Penalty set stored
  as an ignore set, so the zero Policy ignores none. `domain.NewPolicy`
  accepts the selected driver's normalized ignored set. The firewall
  `Factory` port gains a method exposing the configured normalized ignored
  set (nil ignores none); every factory implementation and test double
  provides it. The command is the only place that combines the selected
  factory's filter with the exclusion policy. The engine still imports no
  driver, and merge logic otherwise stays unchanged.
- **Compile classification order**: the compiler validates Penalty shape,
  limit rate and Target first (malformed → skipped with the existing
  reason), then applies the ignored-Penalty set (→ new ignored outcome),
  then subtracts exclusions (fully excluded Target → skipped). Ignored
  Reports never enter merge entries. Compilation returns rules, skips and
  ignored records carrying rule, Target and Penalty; ignored Reports are
  not mutated in the document.
- **Outcome observability**: the cycle's `compiled ban rules` info line
  always gains `ignored=<count>` (zero included), preserving `reports`,
  `rules` and `skipped`. Each ignored Report logs once per cycle at debug
  as `ignored report` with `rule`, `target` and `penalty`. Existing
  skipped-Report warning/count and declined-feature warning/count behavior
  stay unchanged. Declines continue to be reported on skipped cycles.
- **Dry-run**: `--dry-run` stdout prints the compiled Ban rules as
  indented JSON after filtering, then the driver's plan as today; no
  ignored lines are added to the plan because the driver never receives
  ignored Reports. Stderr carries the compile summary and debug logs like
  any cycle.
- **Ruleset identity**: the driver's rolling hash continues to fold its
  effective rules and enforcement scopes; the filter configuration itself
  is not an extra hash field. Changing the filter changes the hash when
  the effective rules change, and leaves it unchanged when they do not.
- **Documentation and domain record**: operator documentation, usage text
  and log examples describe both flags, pre-merge semantics, the
  allowlist-candidate rule for `limit-req-rate`, all-ignored behavior, the
  always-present ignored count and the debug per-record line. The glossary
  **Penalty filter** term and ADR 0033 record the model and the decision
  to filter before compilation.

## Testing Decisions

A good test asserts external behavior at an existing seam — compiled Ban
rules handed to the driver, log output, dry-run bytes, validation errors,
or the exposed factory filter — not internal Policy layout, helper
functions or merge implementation. Prefer the highest existing seam and
avoid new seams.

- **Primary seam — update cycle against a fake report endpoint with the
  recording firewall stub**: exercise compiling and installing through the
  real fetch → parse → compile → apply path, asserting the Ban rules
  handed to the driver, returned skips and logs. This is the existing
  seam for penalty mapping, merge policy, exclusions, skipped counts,
  declined features, dry-run plan/hash and cycle logs. Extend it with:
  ignore/enforce filters producing the expected effective rules; tie
  fallback when an ignored stricter Penalty would previously have won;
  ignored limits not suppressing combined dimensions; ignored narrower
  reports not carving exceptions; validation-before-ignore-before-exclusion
  classification; malformed Reports staying skipped while ignored; all
  five ignored yielding an empty ruleset; default equivalence and hash
  stability; `limit-req-rate` allowlisted still declining; `ignored=N`
  summary, debug-only per-record lines and unchanged skipped/declined
  warnings; dry-run compiled JSON/plan output with active filtering.
- **Flag-parsing seam — nftables factory**: bind flags to a pflag set,
  parse args, run validation and inspect the exposed normalized ignored
  set without privileges or netlink. This mirrors existing factory tests
  for hook/netns/scope validation, flag grouping, duplicates and refused
  values. Cover comma lists, repeats, duplicates, unknown/empty values,
  mutual exclusion, allowlist complement, explicit all-five equivalence,
  all-ignored validity, and `limit-req-rate` acceptance. Flag ownership
  and unselected-driver refusal are asserted at the existing firewall
  registry seam with its stub factories, as today.
- **No command-run seam**: the command wiring stays deliberately untested
  at the executable boundary per the existing registry convention; its
  behavior is owned by the factory and registry seams and enforced by the
  compiler when the new Factory method is added. No nftables kernel
  encoding changes, so no new root-gated kernel test is needed; existing
  nftables driver plan/hash tests continue to pin unchanged effective-rule
  behavior for surviving Ban rules.
- **Prior art**: the update-cycle tests around penalty mapping, merge
  policy, exclusions, skipped logs/counts, declined features, dry-run plan
  and hash; the nftables factory validation/flag-group/dedup tests; and
  the firewall registry selection/flag-ownership tests.

## Out of Scope

- Penalty-filter flags on firewall drivers other than nftables.
- Filtering by Target, Reason, Chain, rule ID or report metadata.
- Changing the merge policy, strictness ordering or specificity rules.
- Changing the nftables driver's Penalty mapping, declination behavior or
  kernel encoding.
- Changing bandage, the report document contract or the rules DSL.
- Persisting filter state, per-target filters, or configuration-file
  support for the flags.
- Migrating existing installed rulesets or adding filter configuration to
  the ruleset hash independently of effective rules.

## Further Notes

- Settled through a grilling and domain-modeling session; ADR 0033 and the
  glossary **Penalty filter** entry are already recorded.
- Implementation tickets are tracked separately under this feature's
  `issues/` directory in the local Markdown tracker.
- The distinction to preserve in code, logs and docs is: skipped means the
  document or policy rejected a Record as unusable; ignored means a valid
  Report was deliberately removed by the Penalty filter; declined means a
  surviving Ban rule's driver cannot apply its stated Penalty.
