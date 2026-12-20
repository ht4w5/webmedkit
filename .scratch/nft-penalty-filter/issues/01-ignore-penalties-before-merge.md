# 01: Ignore selected Penalties before merge

**What to build:** An operator can pass `--nft-ignore-penalties` (comma list or repeat, exact Penalty names, deduplicated, unknown or empty values refused at startup) and see its effect end to end. The nftables factory validates the values and exposes a normalized ignored-Penalty set through the firewall factory seam; the command feeds that set into the compile policy; ignored Reports are removed before merge so they cannot win specificity ties, suppress dimensionally combined limits, or carve exceptions under a broader Ban rule. The flag is grouped under the nftables driver and refused with an unselected driver. Ignored, skipped and declined stay distinct in logs and dry-run output.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] `--nft-ignore-penalties` accepts comma lists and repeats over the exact five Penalty names (`drop`, `reject`, `limit-pkt-rate`, `limit-bandwidth`, `limit-req-rate`), strict lowercase; duplicates deduplicate silently; unknown or empty values fail startup validation naming the flag and offending value.
- [ ] The nftables factory exposes its normalized ignored-Penalty set through the firewall factory seam, all factory implementations and test doubles provide it, and the command passes the selected factory's set into the compile policy while the engine continues to import no driver.
- [ ] The compile policy stores the ignored set with the zero policy ignoring none; ignored Reports are removed before merge entries, so they cannot win a specificity tie, suppress a combined limit, or carve an exception under a broader Ban rule.
- [ ] Classification order is validation first (malformed Penalty/rate/Target → skipped with existing reason), then the ignored set (→ ignored), then exclusion subtraction (fully excluded Target with ignored Penalty → ignored); ignored Reports never mutate the report document.
- [ ] Ignoring a valid Penalty produces no Ban rule and no decline; ignoring all five Penalty types is valid and compiles to an empty ruleset; ignoring `limit-req-rate` removes the driver decline because the Report never reaches the driver.
- [ ] Omitting the flag preserves the current effective rules and ruleset hash; the `compiled ban rules` summary line always gains `ignored=<count>` preserving `reports`, `rules` and `skipped`.
- [ ] Each ignored Report logs once per cycle at debug as `ignored report` with `rule`, `target` and `penalty`; skipped-Report and declined-feature warnings/counts keep their existing behavior.
- [ ] `--dry-run` prints post-filter compiled Ban rules as JSON and adds no ignored plan lines, while stderr carries the compile summary and debug logs.
- [ ] End-to-end update-cycle tests cover filtering, tie fallback, combined-limit survival, specificity carve, validation/exclusion classification, all-ignored empty ruleset, default hash stability, logging and dry-run output; factory/registry tests cover flag grammar, validation, grouping and unselected-driver refusal.
- [ ] Operator documentation and usage text cover the ignore flag, pre-merge Penalty filter semantics, the ignored/skipped/declined distinction, and updated log examples; ADR 0033 and the glossary **Penalty filter** term are consistent with the behavior.

## Comments
