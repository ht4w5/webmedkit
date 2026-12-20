# 02: Enforce-only Penalty allowlist

**What to build:** An operator can pass `--nft-enforce-penalties` to select which Penalty types are candidates for the nftables driver. The factory parses the flag with the same grammar and validation as the ignore flag, converts an explicit allowlist to its complement as the ignored set, and refuses both flags set together at startup naming both flags. Explicitly naming all five Penalty types is equivalent to omitting the flag; `limit-req-rate` is accepted as a candidate and the driver still declines matching Ban rules with the existing reason; an effective all-ignored selection remains valid and produces an empty ruleset. Usage text and operator documentation cover both flags, mutual exclusion, the `limit-req-rate` candidate rule and the allowlist-to-ignore-set relationship.

**Blocked by:** 01 — Ignore selected Penalties before merge

**Status:** ready-for-agent

- [ ] `--nft-enforce-penalties` accepts comma lists and repeats over the exact five Penalty names with identical grammar, deduplication and startup refusal behavior as the ignore flag, grouped under the nftables driver and refused with an unselected driver.
- [ ] Setting both `--nft-enforce-penalties` and `--nft-ignore-penalties` non-empty fails startup validation naming both flags; omitting the enforcement flag means all five Penalty types are candidates.
- [ ] An explicit allowlist converts to its complement as the ignored-Penalty set; naming all five is equivalent to omitting the flag, including unchanged effective rules and hash; an effective selection that ignores all five remains valid and yields an empty ruleset.
- [ ] `limit-req-rate` is accepted in an explicit enforcement allowlist; surviving Ban rules with that stance still reach the driver and are declined loudly with the existing reason, warning and count.
- [ ] End-to-end update-cycle tests cover allowlist filtering, explicit all-five equivalence, mutual-exclusion refusal, `limit-req-rate` candidate decline, and tie-fallback/combined-limit behavior under allowlist filtering; factory tests cover parsing, validation, conversion and flag interaction.
- [ ] Usage text and operator documentation describe both flags, their mutual exclusion, the `limit-req-rate` candidate behavior, the allowlist-to-ignore-set conversion and that naming all five equals the default.

## Comments
