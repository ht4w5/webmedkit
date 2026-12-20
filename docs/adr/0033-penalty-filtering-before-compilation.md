# Penalty filtering happens before compilation

The nftables driver's flags grow a **Penalty filter** for the operator:
`--nft-enforce-penalties` (allowlist) and `--nft-ignore-penalties`
(denylist), mutually exclusive, over the closed five-value Penalty
vocabulary, comma lists or repeats. Omitting both leaves the run exactly
as today; naming all five in the allowlist is the same as omitting it.
`limit-req-rate` remains a valid allowlist candidate — the driver still
declines every surviving request-rate ban rule with the existing reason
(ADR 0012 stands for every rule that reaches the driver). Filtering every
penalty type is valid and compiles to the empty ruleset the document
already permits.

Ignoring happens **before the merge**, not as a post-merge skip inside
the driver. Ignored penalty recommendations take no part in compilation:
they never win a specificity tie over a surviving recommendation, never
suppress a dimensionally combined limit, and never carve an exception
under a broader ban rule. The filter therefore lives in the compile
policy as a normalized ignored-penalty set owned by the domain, fed by
the selected driver's factory through the firewall seam; the nftables
factory owns the flags, their validation, and turning an allowlist into
its complement.

The three outcomes stay distinct: a report that fails validation or is
fully excluded is *skipped* with its existing warning; a valid report the
Penalty filter removes is *ignored*; a ban rule a driver cannot apply is
*declined*. Report validation precedes the filter, which precedes
exclusion subtraction. Ignored reports are counted in the compile
summary (`ignored=N`) and named only at debug level, are absent from the
compiled JSON and the driver plan, and never appear as declines.

Considered: dropping ignored rules inside the nftables driver after the
merge (rejected: a tie between `drop` and `reject` at one Target already
resolved to `drop`, so ignoring `drop` left no rule even though `reject`
was recommended — the filter would hide a surviving recommendation, and
the fix would be an invented fallback); making the flags engine-level
(rejected: selecting what an enforcement surface honours is driver
configuration per ADR 0012, even though the merge semantics belong to
compilation); refusing `limit-req-rate` in an explicit allowlist
(rejected: the default already includes all five and declines it, so an
explicit list naming all five must describe the same run).
