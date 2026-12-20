# splint: installing ban rules

`splint` is the companion binary that turns bandage's advice into
enforcement. It fetches the report document (`GET /api/reports`, see
[the report document](reports.md)) on a fixed interval, removes the
Reports the selected driver's **[Penalty filter](../GLOSSARY.md)**
ignores, compiles every remaining [Report](../GLOSSARY.md) into
[ban rules](../GLOSSARY.md) - the Report's [Target](../GLOSSARY.md)
prefixes plus the [Penalty](../GLOSSARY.md) as stated - and installs
them through the selected **[firewall driver](../GLOSSARY.md)**
(`--firewall`, nftables by default). The bandage daemon produces
Reports and never enforces; `splint` is the tool that derives ban rules
from Reports and installs them.

One binary serves every enforcement surface. The engine - report
fetch, contract parsing, exclusions, the Penalty filter's compile-side
application, the merge policy, the update lifecycle - speaks only ban
rules. Everything about the enforcement surface belongs to the firewall
driver: where to enforce (its targeting), what to police (its
enforcement scopes), which Penalty types the run enforces or leaves out
(its [Penalty filter](../GLOSSARY.md)), how each Penalty becomes real,
and its own identity (the ruleset hash, the skip-if-unchanged decision
and the rule counters). A driver applies
each Penalty exactly as stated or declines it loudly - never
substitutes, weakens or tunes - and what it declines is logged and
counted so lost enforcement is visible (the decision of record is
[ADR 0012](adr/0012-enforcement-through-pluggable-firewall-drivers.md)).

This document is structured around drivers: a general section - the
engine's options, the merge policy, the exclusions, the lifecycle and
the `--dry-run` audit recipe - followed by one section per firewall
driver carrying that driver's options, recipes and caveats. The
nftables driver is the one that ships today.

## The update lifecycle

The lifecycle is built to fail at deploy time and never open the
floodgates:

- a **startup test install** runs one full fetch-compile-install before
  the loop begins - a broken flag, endpoint, or kernel exits non-zero at
  deploy time, not at ban time;
- every **update interval** (default 5m, floor 1m) refetches the
  document and rebuilds the ruleset wholesale; values below the 1m
  floor are clamped up with a warning;
- a **failed fetch** keeps the last installed rules with a loud log - a
  bandage outage never opens the floodgates;
- **SIGINT/SIGTERM** reset the owned ruleset before exit, so a clean
  shutdown leaves no stale ban rules;
- **`--dry-run`** prints the compiled ban rules and the driver's plan
  without touching any enforcement surface and without privileges.

The report document is consumed as published: `splint` parses the
contract, ignores unknown fields, refuses a document `version` it does
not know (keeping the last installed rules), and skips individual
semantically invalid Reports with a log and a counter instead of failing
the cycle - a report with a missing or unknown Penalty, a bad rate, or
an unparseable or fully excluded Target. A structurally broken document
(a JSON type mismatch) fails the whole cycle deliberately: corruption
is loud, never silently dropped.

Three outcomes stay distinct. A **skipped** Report is invalid or fully
excluded: it is warned per record and counted in `skipped`. An
**ignored** Report is valid but deliberately removed by the selected
driver's Penalty filter before the merge: it is counted in `ignored`
and logged per record only at debug level (see
[the nftables Penalty filter](#penalty-filter-ignored-reports-before-the-merge)).
A **declined** Ban rule is one the driver cannot apply: it is warned per
rule and feature each cycle and counted in `declined`. Skipped Reports
are classified before the filter, which is classified before exclusion
subtraction.

## Engine options

These options configure the engine - the fetch, the policy and the
lifecycle. Driver-specific options live in the driver's own section;
`splint --help` groups the flags by owner (engine options first, then
one group per registered driver), verbatim as built:

```text
Usage of splint:

engine options:
      --cacert string              CA certificate file
      --cert string                client certificate file
  -d, --dry-run                    fetch and print the compiled ban rules once without installing
  -x, --exclude-prefix strings     prefix subtracted from every ban rule's Target set (repeatable)
  -p, --exclude-private            exclude RFC1918 and ULA targets (default true)
  -t, --fetch-timeout duration     set fetch HTTP timeout (default 10s)
      --firewall string            firewall driver: nftables (default "nftables")
      --key string                 client key file
  -l, --log-level string           log level: debug, info, warn or error (default "info")
  -i, --update-interval duration   report document update interval (clamped to a 1m floor) (default 5m0s)
  -u, --url string                 URL of the bandage report document
  -v, --version                    print version and exit

nftables driver options:
      --nft-egress-l4proto strings      egress scope transport protocol: tcp or udp (comma list or repeatable) (default [tcp,udp])
      --nft-egress-saddr strings        egress scope source address or prefix (comma list or repeatable; default: all)
      --nft-egress-sport strings        egress scope source port 1-65535 (comma list or repeatable; default: all)
      --nft-enforce-penalties strings   penalty types enforced before merge: drop, reject, limit-pkt-rate, limit-bandwidth or limit-req-rate (comma list or repeatable; default: all)
      --nft-hook string                 enforcement hook: input or prerouting (default "input")
      --nft-ignore-penalties strings    penalty types ignored before merge: drop, reject, limit-pkt-rate, limit-bandwidth or limit-req-rate (comma list or repeatable; default: none)
      --nft-ingress-daddr strings       ingress scope destination address or prefix (comma list or repeatable; default: all)
      --nft-ingress-dport strings       ingress scope destination port 1-65535 (comma list or repeatable; default: all)
      --nft-ingress-l4proto strings     ingress scope transport protocol: tcp or udp (comma list or repeatable) (default [tcp,udp])
      --nft-netns stringArray           target network namespace nsfs path (repeatable; default: the current namespace)
```

| flag | default | meaning |
|---|---|---|
| `--firewall` | `nftables` | Firewall driver selected from the registry. An unknown value is refused at startup, listing the known drivers. Driver-specific flags live in their driver's own group (`--nft-*` for nftables); a flag of an unselected driver, set explicitly, is a usage error. |
| `--url`, `-u` | (required) | URL of the report document - bandage's `GET /api/reports`, e.g. `http://127.0.0.1:8080/api/reports`. `http` or `https` with a host. |
| `--cacert` | - | CA certificate file used to verify the bandage server's certificate (HTTPS). |
| `--cert` | - | Client certificate file presented to the server (mutual TLS). Must be given together with `--key`. |
| `--key` | - | Client key file. Must be given together with `--cert`. |
| `--fetch-timeout`, `-t` | `10s` | HTTP timeout for fetching the report document. Values below 1s are refused at startup. |
| `--update-interval`, `-i` | `5m` | How often the report document is refetched and the ruleset rebuilt. Values below 1m are clamped up to the 1m floor (with a warning). |
| `--exclude-prefix`, `-x` | - | Prefix subtracted from every ban rule's Target set, repeatable. A bare address counts as its host prefix. |
| `--exclude-private`, `-p` | `true` | Also exclude RFC1918 and ULA Targets. `--exclude-private=false` opts out. |
| `--dry-run`, `-d` | `false` | Fetch once, print the compiled ban rules, the driver's plan and its hash, exit - no enforcement surface touched, no privileges. |
| `--log-level`, `-l` | `info` | Log level: `debug`, `info`, `warn` or `error`. |
| `--version`, `-v` | - | Print build identity and exit. |

Exit codes: `0` a clean run (including `--dry-run` and `--version`), `1`
a configuration, load or run error (a refused flag value, a missing
`--url`, a failed fetch), `2` a refused command line (an unknown flag,
an unknown `--firewall` driver, a flag of an unselected driver). An
unknown driver value prints the known ones:

```text
unknown firewall driver "bogus" (known drivers: nftables)
```

Operator logs go to stderr; `--dry-run` output goes to stdout.

There is deliberately no insecure mode: an unverified server is
refused, never accepted.

## Merge policy

Reports removed by the selected driver's Penalty filter are not in
this merge at all - they resolve as if they did not exist, so an
ignored Report cannot win a specificity tie, suppress a combined
limit, or carve an exception under a broader ban rule
([Penalty filter](../GLOSSARY.md), [ADR 0033](adr/0033-penalty-filtering-before-compilation.md)).

Overlapping Reports resolve by most specific Target first, with the
strictest Penalty breaking ties:

1. **The most specific Target wins, both ways**: the longer-prefix
   Report decides its own prefixes whether its Penalty is weaker or
   stronger than the broader one - a `/32` Report can carve an
   exception under a `/16` ban rule, or tighten it.
2. **Ties on specificity resolve strictest first**: `drop` > `reject` >
   limits; within one limit action, a smaller `rate` is stricter.
3. **Dimensionally incomparable limits at a tie are combined** - one
   meter per dimension (packet rate, bandwidth, request rate), all
   enforced. No recommendation is lost to an invented ordering.

Reports group by (address family, prefix length, Penalty) into one ban
rule per group holding an equal-length prefix set; ban rules order by
prefix length descending, then strictness - prefix length and strictness
alone are what nftables first-match reproduces. Equal-length groups
order by rate ascending, then family, for deterministic serialization.
The result does not depend on the order of the document's Reports.

## Exclusions

Exclusions are subtracted from every Target before the merge -
engine-side, before any driver sees the rules - overriding every
Report:

- **Always excluded, never re-includable:** loopback (`127.0.0.0/8`,
  `::1/128`) and link-local (`169.254.0.0/16`, `fe80::/10`).
- **Excluded by default:** RFC1918 (`10.0.0.0/8`, `172.16.0.0/12`,
  `192.168.0.0/16`) and ULA (`fc00::/7`) - opt out with
  `--exclude-private=false`.
- **Operator exclusions:** `--exclude-prefix` adds to the list.

A Target fully covered by exclusions becomes no ban rule at all: its
Report is skipped with a log and is counted in the cycle's `skipped`
count. A partially covered Target keeps only its residual prefixes.
Filtering precedes exclusion subtraction: a Report whose Penalty is
ignored counts as ignored, not skipped, even when its Target is fully
excluded.

## Auditing with --dry-run

Preview and verify a ruleset before enforcing it: run `splint` with
`--dry-run` and **the same flags the service will run with** - the
exclusion flags change the compiled ruleset and the driver's targeting
and scope flags change the driver's effective rules and hash, so audit
exactly what you will deploy:

```console
$ bin/splint --dry-run --url http://127.0.0.1:8080/api/reports \
    --nft-ingress-daddr 203.0.113.10/32 --nft-ingress-dport 443 \
    --nft-egress-saddr 203.0.113.10/32 --nft-egress-sport 443
```

The output on stdout has three parts: the compiled ban rules as
indented JSON - after the Penalty filter and exclusion subtraction, so
ignored Reports are absent and add no plan lines - the driver's plan -
each direction's effective scope line (`scope=…`), one line per
effective rule (`stance=… rate=… placement=…` - with `rate=-` for
non-limits) plus the declines with reasons - and the ruleset's rolling
hash as `hash=<hex>`. Skipped Reports, ignored Reports (debug level)
and the cycle summary are logged on stderr. The same run with no scope
flags - every port and address, the protocol gate at its `tcp,udp`
default - against the report document's canonical example
(docs/reports.md) prints:

```text
[
  {
    "targets": [
      "203.0.113.7/32"
    ],
    "stance": "limit-bandwidth",
    "rate": 1000000
  }
]
scope=ingress l4proto=tcp,udp dport=all daddr=all
scope=egress l4proto=tcp,udp sport=all saddr=all
stance=limit-bandwidth rate=1000000 placement=egress@output
hash=11a54eb2
```

A document whose second Report carries a request-rate Penalty and
whose third Targets a fully excluded address shows what a decline and a
skip look like - stdout first, then the stderr log:

```text
[
  {
    "targets": [
      "203.0.113.7/32"
    ],
    "stance": "drop"
  },
  {
    "targets": [
      "203.0.113.9/32"
    ],
    "stance": "limit-req-rate",
    "rate": 5
  }
]
scope=ingress l4proto=tcp,udp dport=all daddr=all
scope=egress l4proto=tcp,udp sport=all saddr=all
stance=drop rate=- placement=ingress@input
declined rule=1 feature=limit-req-rate reason=application-layer intent; never faked at the packet layer
hash=329a9886
```

```text
WRN skipped report reason="target: fully excluded (got \"10.0.0.5/32\")" rule=lan-noise target=10.0.0.5/32
INF compiled ban rules ignored=0 reports=3 rules=2 skipped=1
```

Reading the output:

- **`targets`** are the ban rule's Target prefixes after exclusion subtraction;
  targeting and the enforcement scopes are driver configuration, not
  part of the ban rule - they shape the plan's effective rules and the
  hash.
- **`scope=…`** states one direction's effective enforcement scope in
  the packet fields it matches - `dport`/`daddr` on ingress,
  `sport`/`saddr` on egress, `l4proto` always - with `all` for an empty
  (match-all) set. The two lines are the whole enforcement surface.
- **`stance` and `rate`** name the compiled Penalty; the plan line's
  `placement` names where the driver puts it (an opaque label like
  `egress@output`), and a Penalty the driver declines prints as a
  `declined rule=… feature=… reason=…` line instead of a plan line.
- **Ignored Reports are absent** from the compiled JSON and the plan:
  the selected driver's Penalty filter removes them before the merge,
  so stdout shows only what will be considered for enforcement.
- **`hash=<hex>`** is the ruleset's rolling hash. The same hash appears
  in every cycle's `installed ban rules` log line, so an audited
  dry-run correlates with what the running installer later installs -
  and unchanged hashes mean the install is skipped.
- With several enforcement points the compiled rules print once and
  each driver instance's plan follows, headed by `point=<label>`:

```text
point=/run/netns/a
scope=ingress l4proto=tcp,udp dport=all daddr=all
scope=egress l4proto=tcp,udp sport=all saddr=all
stance=drop rate=- placement=ingress@input
declined rule=1 feature=limit-req-rate reason=application-layer intent; never faked at the packet layer
hash=329a9886
point=/run/netns/b
scope=ingress l4proto=tcp,udp dport=all daddr=all
scope=egress l4proto=tcp,udp sport=all saddr=all
stance=drop rate=- placement=ingress@input
declined rule=1 feature=limit-req-rate reason=application-layer intent; never faked at the packet layer
hash=329a9886
```

Verify before enforcing: check that every Penalty in the document
resolves to the stance you expect, that no Target in `targets` is one
you rely on (jump boxes, monitoring), that the two `scope=` lines
state exactly what each direction sees on the wire, and that the
`hash=` matches on a second identical run. Then deploy the same flags
via the sample unit.

## Firewall drivers

One firewall driver serves the whole run (`--firewall`; mixing drivers
per enforcement point is out of scope). The driver owns its targeting,
its enforcement scopes and its identity: the rolling hash folds its
**effective** rules and both enforcement scopes - after the Penalties
it declines and whatever it drops - so changing driver configuration
re-enforces (the rules or the scopes changed), and its
skip-if-unchanged probe and counter read-back are its own. A flag set explicitly that belongs to an unselected
driver is refused at startup (`flag --X belongs to the Y driver, not
the selected Z driver`, exit 2). What a driver declines is logged per
rule and feature at every cycle.

### The nftables driver

The nftables firewall driver (`--firewall nftables`, the default)
installs ban rules into a wholly-owned nftables table (`splint`, inet
family) in the host's - or a chosen container's - network namespace.

#### Driver options

| flag | default | meaning |
|---|---|---|
| `--nft-hook` | `input` | Enforcement hook: `input` (a web server host) or `prerouting` (a routing box or a NAT front end). Anything else is refused at startup. |
| `--nft-netns` | (current namespace) | Target network namespace as a literal nsfs path, repeatable. **Replaces** the default target rather than adding to it. Empty values and duplicates are refused at startup. |
| `--nft-ingress-daddr` | (all addresses) | Ingress scope: destination address or prefix the ingress direction matches - comma list or repeatable. A bare address counts as its host prefix. |
| `--nft-ingress-dport` | (all ports) | Ingress scope: destination port the ingress direction matches - comma list or repeatable, values 1–65535. |
| `--nft-ingress-l4proto` | `tcp,udp` | Ingress scope: transport protocol the ingress direction matches - comma list or repeatable, strict `tcp` or `udp`. |
| `--nft-egress-saddr` | (all addresses) | Egress scope: source address or prefix the egress direction matches - comma list or repeatable. A bare address counts as its host prefix. |
| `--nft-egress-sport` | (all ports) | Egress scope: source port the egress direction matches - comma list or repeatable, values 1–65535. |
| `--nft-egress-l4proto` | `tcp,udp` | Egress scope: transport protocol the egress direction matches - comma list or repeatable, strict `tcp` or `udp`. |
| `--nft-enforce-penalties` | (all five) | Penalty filter allowlist: Penalty types the run keeps as candidates before the merge - comma list or repeatable, exact lowercase `drop`, `reject`, `limit-pkt-rate`, `limit-bandwidth`, `limit-req-rate`. An explicit allowlist converts to its complement as the ignored set; naming all five is equivalent to omitting the flag. `limit-req-rate` is a valid candidate (surviving Ban rules are still declined by the driver). Mutually exclusive with `--nft-ignore-penalties`. Duplicates deduplicate silently; unknown, uppercase or empty values are refused at startup naming the flag and the offending value. |
| `--nft-ignore-penalties` | (none) | Penalty filter denylist: Penalty types removed before the merge - comma list or repeatable, exact lowercase `drop`, `reject`, `limit-pkt-rate`, `limit-bandwidth`, `limit-req-rate`. Mutually exclusive with `--nft-enforce-penalties`. Duplicates deduplicate silently; unknown, uppercase or empty values are refused at startup naming the flag and the offending value. |

#### Penalty filter: ignored Reports before the merge

The **[Penalty filter](../GLOSSARY.md)** is the operator's selection of
which Penalty types an enforcement run keeps as candidates and which it
leaves out before merging Reports into Ban rules
([ADR 0033](adr/0033-penalty-filtering-before-compilation.md)). The
nftables driver owns both filter flags; setting either while another
firewall driver is selected is refused at startup like any other driver
flag.

The two flags are mutually exclusive:

- `--nft-enforce-penalties` is the allowlist: the Penalty types the run
  keeps as candidates. Omitting the flag means all five Penalty types
  are candidates - the unchanged default. An explicit allowlist
  converts to its complement as the ignored set, so naming all five is
  equivalent to omitting the flag (the same effective rules and ruleset
  hash).
- `--nft-ignore-penalties` is the denylist: the Penalty types removed
  from enforcement. Omitting the flag ignores none.

Setting both flags non-empty is refused at startup, naming both flags:

```text
--nft-enforce-penalties and --nft-ignore-penalties are mutually exclusive
```

Each value is one of the report contract's exact five Penalty names -
`drop`, `reject`, `limit-pkt-rate`, `limit-bandwidth`, `limit-req-rate`
- accepted as a comma list or repeated flags. Duplicates deduplicate
silently; unknown, uppercase or empty values are refused at startup,
naming the flag and the offending value:

```text
--nft-enforce-penalties: must be one of drop, reject, limit-pkt-rate, limit-bandwidth or limit-req-rate (got "throttle")
```

The selected driver's factory exposes the normalized ignored set
through the firewall seam and the command feeds it into the compile
policy, so filtering happens **before the merge**, not as a post-merge
skip inside the driver. Ignored Reports take no part in compilation:
they cannot win a specificity tie over a surviving recommendation
(leaving `drop` out at a tie with `reject` keeps the `reject`
recommendation enforced), cannot suppress a dimensionally combined
limit (the surviving limit dimensions still combine), and cannot carve
an exception under a broader ban rule. Ignored Reports never reach the
driver - they are absent from the compiled Ban rules JSON and the
driver's plan, never appear as declines, and the filter configuration
is not an extra ruleset-hash field: changing it changes the hash only
when the effective rules change. Omitting both flags leaves the run
exactly as before.

An explicit allowlist names candidate Penalty types reaching the
compiler: `limit-req-rate` is a valid allowlist candidate (and naming
all five includes it, just as the default does), so a surviving
`limit-req-rate` Ban rule still reaches the nftables driver and is
declined with the existing reason, warning and count. Removing
`limit-req-rate` from the candidates - by ignoring it with
`--nft-ignore-penalties` or by omitting it from
`--nft-enforce-penalties` - removes those Reports before the driver,
so no decline is logged for them.

Ignoring all five Penalty types is valid and compiles to the same empty
ruleset an empty report document already produces.

The three outcome words stay distinct:

- **skipped** - a Report the compiler could not use: a missing or
  unknown Penalty, a bad rate, an unparseable Target, or a fully
  excluded Target. Existing per-record warning and `skipped` count.
- **ignored** - a valid Report the Penalty filter deliberately removed
  before the merge. Counted in the cycle's `ignored` count (always
  logged, zero included) and logged per record only at debug level as
  `ignored report` with its `rule`, `target` and `penalty`.
- **declined** - a surviving Ban rule the driver cannot apply (for
  nftables, `limit-req-rate`). Existing per-rule/feature warning and
  `declined` count.

Validation precedes the filter, which precedes exclusion subtraction: a
malformed Report stays skipped even when its Penalty is ignored, and a
fully excluded Target whose Penalty is filtered out counts as ignored
rather than skipped.

#### Targeting: network namespaces and stable handles

`--nft-netns` targets one network namespace per flag value; the flags
are repeatable so one instance can enforce the same compiled ban rules
across several containers and the host (addressed by its own nsfs
path) - one driver instance per nsfs path, one fetch-compile serving
all of them. `--nft-netns` **replaces** the default target - the
current namespace is only included if you pass its path too. The nsfs
path is re-opened every cycle, so a recreated container is picked up
through a stable handle; a namespace that cannot be opened is warned
and skipped for the cycle.

**Stable handle via an `ip netns attach`-style name.** `ip netns attach
NAME PID` creates a named handle at `/run/netns/NAME` for whatever
namespace PID lives in (root required):

```console
$ ip netns attach splint-web "$(pgrep -n nginx)"
$ splint --url http://127.0.0.1:8080/api/reports --nft-netns /run/netns/splint-web
```

When the process is recreated, re-attach the name to its new pid
(`ip netns attach` again) and the next cycle picks it up - the path
never changes:

```console
$ ip netns attach splint-web "$(pgrep -n nginx)"
```

**Docker's per-pid namespace path.** A container's namespace is at
`/proc/<pid>/ns/net`, where `<pid>` is the container's init pid on the
host:

```console
$ docker inspect -f '{{.State.Pid}}' web
23456
$ splint --url http://127.0.0.1:8080/api/reports --nft-netns /proc/23456/ns/net
```

This handle dies with the container: a recreated container has a new
pid, and the stale path is warned and skipped each cycle. For a handle
that survives recreation, prefer the named form above and re-attach on
restart:

```console
$ ip netns attach splint-web "$(docker inspect -f '{{.State.Pid}}' web)"
$ splint --url http://127.0.0.1:8080/api/reports --nft-netns /run/netns/splint-web
```

**One instance per enforcement point.** Each instance wholly owns the
`splint` table in every namespace it targets; two instances targeting
the same namespace fight over it. Use `--nft-netns` fan-out inside one
instance instead of stacking instances.

#### Enforcement scope: the two scopes

Every conversation with the protected service runs in two directions:
the **[ingress](../GLOSSARY.md)** direction - what a ban rule's
[Target](../GLOSSARY.md) sends toward the service, matched by the
Target as source - and the **[egress](../GLOSSARY.md)** direction - the
response sent back to the Target, matched by the Target as
destination. Each direction carries its own
**[enforcement scope](../GLOSSARY.md)**: the protected service's
traffic surface a ban rule reaches beyond its Target - transport
protocols, ports and addresses - named by the packet fields its
direction matches:

| scope | matches the service at | flags |
|---|---|---|
| **ingress scope** | the packet's **destination** fields: destination address, destination port, transport protocol | `--nft-ingress-daddr`, `--nft-ingress-dport`, `--nft-ingress-l4proto` |
| **egress scope** | the packet's **source** fields: source address, source port, transport protocol | `--nft-egress-saddr`, `--nft-egress-sport`, `--nft-egress-l4proto` |

In every kernel rule the direction's scope matches first - protocol,
then port, then address - then the Target match (the Target as source
on ingress, as destination on egress), then the counter and the
verdict. `drop`, `reject` and `limit-pkt-rate` enforce in the ingress
scope; `limit-bandwidth` meters in the egress scope. It is the scope
that keeps enforcement away from SSH, monitoring and unrelated
forwarded traffic even when a Report targets a broad prefix: a ban
rule touches its Target's service traffic and nothing else. A ban rule
the direction's scope cannot reach at all - an IPv6-only Target under
an IPv4-only scope - declines loudly with a reason instead of
vanishing from the plan; one that only partially fits installs just
the address families the scope reaches.

Scope values take comma lists or repeats, both accumulating; a bare
address counts as its host prefix (`203.0.113.10` is
`203.0.113.10/32`); ports are exact numbers 1–65535 (no ranges);
protocols are strict lowercase `tcp` or `udp`. Ports and addresses
default to all - an empty set matches everything - and protocols
default to `tcp,udp`. Duplicate values resolve to one entry, and
overlapping address prefixes within one scope are refused at startup:
one covers part of the other's traffic, and the enforcement outcome
would not be what the command line states. Every refused value names
its flag and the offending value and exits `1`:

```text
--nft-egress-saddr: overlapping address prefixes (got "10.0.0.0/8" and "10.0.0.5/32")
```

Both scopes are folded into the driver's ruleset hash, so a change to
either re-enforces. Every enforcement point of one instance shares the
two scopes - the `--nft-netns` fan-out included - so a service spread
over several containers states the union of the ports and addresses
each direction sees.

##### Worked example: a port-forwarded web server

The motivating deployment: a containerized web server on a docker
bridge, behind a host that port-forwards public ports to it with
firewalld rich rules. Docker's iptables integration is disabled
(`docker run --iptables=false`), so docker installs no NAT of its own:

```console
# firewall-cmd --add-forward-port=port=443:proto=tcp:toport=8443:toaddr=172.17.0.2
```

The server listens on `172.17.0.2:8443` in the container and publishes
it as `203.0.113.10:443`. The port-forward translates the service's
on-the-wire identity between the hooks the two directions enforce at,
so one conversation carries the service as different packet fields in
each direction:

- the **ingress** direction - the request, matched at prerouting raw,
  before conntrack applies the port-forward - sees the
  **pre-translation** view: the service at the packet's destination
  fields is `203.0.113.10` port `443`;
- the **egress** direction - the response, matched at forward - sees
  the **post-translation** view: the service at the packet's source
  fields is `172.17.0.2` port `8443`, the identity the port-forward
  gave the connection. The response is only translated back to the
  public identity later, at postrouting.

Each scope states the view its hook sees. The run below bans one
client outright (`drop` on `203.0.113.7/32`) and meters another
(`limit-bandwidth` on `203.0.113.8/32`):

```console
$ bin/splint --dry-run --url http://127.0.0.1:8080/api/reports \
    --nft-hook prerouting \
    --nft-ingress-daddr 203.0.113.10/32 --nft-ingress-dport 443 \
    --nft-egress-saddr 172.17.0.2/32 --nft-egress-sport 8443
```

```text
[
  {
    "targets": [
      "203.0.113.7/32"
    ],
    "stance": "drop"
  },
  {
    "targets": [
      "203.0.113.8/32"
    ],
    "stance": "limit-bandwidth",
    "rate": 1000000
  }
]
scope=ingress l4proto=tcp,udp dport=443 daddr=203.0.113.10/32
scope=egress l4proto=tcp,udp sport=8443 saddr=172.17.0.2/32
stance=drop rate=- placement=ingress@prerouting
stance=limit-bandwidth rate=1000000 placement=egress@forward
hash=cd035906
```

The plan is self-contained: `scope=ingress` names the pre-translation
view as the destination fields it matches, `scope=egress` the
post-translation view as the source fields it matches, and the
placement lines name where each direction enforces -
`ingress@prerouting` before conntrack, `egress@forward` in the
response direction. The `drop` discards the banned Target's requests
to the published service and only those: its SSH or monitoring traffic
to the same host falls outside the ingress scope. The meter throttles
the response payload the other client downloads - at the container's
translated source port, which is exactly what the egress scope names.
One shared destination-only scope could state only one of the two
views, and the other side matched nothing, silently; the split is what
makes both sides enforce. (The port-forward forwards `tcp` alone, so
`--nft-ingress-l4proto tcp --nft-egress-l4proto tcp` states the
service exactly; the gate keeps its `tcp,udp` default in the plan
above.)

##### Unscoped bans cover tcp and udp traffic only

The protocol gate is present in every kernel rule, drawn from its
direction's scope - so a ban rule set up with no scope flags covers
`tcp` and `udp` traffic only. ICMP and every other protocol fall
outside all bans. This is a deliberate delta from the removed
shared-scope model, where an unscoped ban matched every protocol
([ADR 0018](adr/0018-per-chain-field-named-enforcement-scopes.md)); a
single-protocol service narrows each direction instead with
`--nft-ingress-l4proto` and `--nft-egress-l4proto`.

##### Migrating from the removed `--nft-service-*` flags

`--nft-service-port` and `--nft-service-address` - the single shared,
destination-only scope both directions used to match - are removed
outright ([ADR 0018](adr/0018-per-chain-field-named-enforcement-scopes.md)),
with no alias or deprecation shim. Passing either is a refused command
line (exit `2`):

```text
unknown flag: --nft-service-port
```

Where NAT never translates the service's identity, the old values
mirror onto both scopes:

| removed | becomes |
|---|---|
| `--nft-service-port 443` | `--nft-ingress-dport 443` and `--nft-egress-sport 443` |
| `--nft-service-address 203.0.113.10/32` | `--nft-ingress-daddr 203.0.113.10/32` and `--nft-egress-saddr 203.0.113.10/32` |

Where NAT does translate it, mirroring is exactly the old mistake:
copy the pre-translation view into the ingress scope and the
post-translation view into the egress scope (the worked example
above). Alongside the flags, three behavioral deltas ride with the new
model: unscoped bans cover `tcp` and `udp` only (above); values take
comma lists as well as repeats and duplicates deduplicate silently;
and overlapping address prefixes within one scope are refused at
startup instead of surfacing inside a kernel batch.

#### The Penalty → nftables mapping

| Penalty (`action`) | nftables construct |
|---|---|
| `drop` | verdict `drop` |
| `reject` | `reject with icmpx admin-prohibited` (TCP gets a reset automatically) |
| `limit-pkt-rate` | one Meter per effective Target prefix: `limit rate over N/second`, then `drop` |
| `limit-bandwidth` | one Meter per effective Target prefix: `limit rate bytes over N/second` on the egress chain, then `drop` |
| `limit-req-rate` | nothing - **declined** with a reason (application-layer intent), logged and counted |

The direction split: one **ingress** chain at the configured hook
carries `drop`, `reject` and `limit-pkt-rate`, matched on source ∈
Target; one **egress** chain carries the `limit-bandwidth` Meters
matched on destination ∈ Target - the response direction the Penalty's
unit names (response-payload bytes). In input mode the egress chain attaches at
output and the ingress chain at input (filter priority 0); in
prerouting mode the egress chain attaches at forward and the ingress
chain at prerouting (raw priority −300, so ingress ban rules run
before conntrack). The placement labels in the dry-run plan name the same
split - `ingress@input` and `egress@output` in input mode,
`ingress@prerouting` and `egress@forward` in prerouting mode.
`limit-req-rate` is application-layer intent and is never faked at the
packet layer: the driver declines it with a reason and the engine logs
and counts every decline (ADR 0012 narrows ADR 0011). Filtering
`limit-req-rate` out - with `--nft-ignore-penalties`, or by omitting it
from `--nft-enforce-penalties` - removes those Reports before the
merge, so they never reach the driver and no decline is logged; when it
is a candidate (the default, or named in the allowlist), every
surviving request-rate Ban rule still declines.

Every limit is an aggregate over the Report's whole Target prefix, not
each host inside it. Every limit Penalty installs one
**[Meter](../GLOSSARY.md)** - the rate-limit state carrying the
Penalty's stated rate - per effective Target prefix (the Report's
Target as narrowed by exclusions) per dimension (packet rate or
response bandwidth), so one noisy prefix never drains a same-rate
sibling's allowed rate, and two limit Penalties on one target never
interfere. Meters carry a derived burst of one second's worth of the
rate (floored), so legitimate micro-bursts survive enforcement. Every ban rule carries a packet/byte counter on
the traffic the rule matches - never the traffic the enforcement scope
or Target match lets past; nonzero hits are logged at each install - "since the
last change" (see the cycle logs below). A metered rule's hit also
breaks down per effective Target prefix - one `meter hit` line per
prefix - so the log shows which limited prefix is consuming its budget.

#### Known limitation: first-match meter stances

A rate meter matches only once its rate is exceeded: the drop applies
to the excess while in-rate traffic falls through to the next rule. So
when a meter stance carves an exception under a broader ban rule (the
merge policy puts the more specific Target first), the in-rate traffic
of that Target is **not** exempted - it falls through the meter rule
and the broader ban rule below still drops it. This first-match nuance
is a known limitation of the nftables driver; fixing it is a
driver-policy question, not part of this tool's contract.

#### Driver caveats

- **Kernel floor: reject at prerouting needs roughly Linux 5.9.** On
  older kernels pick `--nft-hook input`; the startup test install is
  the guard - an unsupported hook fails at deploy time, not at ban
  time.
- **An unreachable enforcement point only warns.** A wrong
  `--nft-netns` path is warned and skipped every cycle - including at
  the startup test install, which can still report `ok` (as captured,
  excerpt):

```text
WRN enforcement point unreachable; skipping for the cycle error="apply: enforcement point unreachable: open netns /run/netns/nonexistent: open /run/netns/nonexistent: no such file or directory" point=/run/netns/nonexistent
INF startup test install ok
```

  After enabling the service, check the journal for `installed ban
  rules` on every target you intended.

## Deploying: the sample systemd unit

The repo ships a sample unit at
[`configs/splint.service`](../configs/splint.service). It runs
`splint` against a bandage endpoint on the host namespace:

```text
ExecStart=/usr/local/bin/splint --url http://127.0.0.1:8080/api/reports
```

Install and enable:

```console
$ make build
$ install -m 0755 bin/splint /usr/local/bin/splint
$ install -m 0644 configs/splint.service /etc/systemd/system/splint.service
# edit /etc/systemd/system/splint.service: point --url at your
# bandage endpoint (and add the flags you audited with --dry-run)
$ systemctl daemon-reload
$ systemctl enable --now splint
$ journalctl -u splint -f
```

`systemctl start` performs the startup test install; the journal shows
`startup test install ok` when the endpoint, flags and kernel all
check out. Installing nftables rules needs `CAP_NET_ADMIN` - the sample
unit runs as root by default and carries a commented block for a
dedicated user instead: the `useradd` step to create it, and the
capability grants (the only thing splint needs from root) once it
exists. A startup test install that keeps failing
(broken flags, endpoint or kernel) stops retrying and leaves the unit
failed - `systemctl status splint` says why.

`systemctl stop` is SIGTERM: the owned ruleset is reset before exit, so
stopping the service removes its ban rules. (A *crashed* installer
cannot reset - see the caveats.)

### The cycle logs

A full session as captured against a scratch endpoint (timestamps
omitted; the hash and counter values are that run's - yours follow
your own document and traffic; the document held a `limit-pkt-rate`
Report and a `limit-req-rate` Report, ten packets arrived from the ban rule's
Target between installs, the endpoint went down before one cycle and
came back with one more `limit-pkt-rate` Report, and SIGTERM ended the run):

```text
INF compiled ban rules ignored=0 reports=2 rules=2 skipped=0
INF installed ban rules declined=1 hash=329a9886 point=current rules=2
WRN declined ban rule feature feature=limit-req-rate point=current reason="application-layer intent; never faked at the packet layer" rule=1
INF startup test install ok
ERR update failed; keeping last installed rules error="fetch: Get \"http://127.0.0.1:18090/api/reports\": dial tcp 127.0.0.1:18090: connect: connection refused"
INF compiled ban rules ignored=0 reports=3 rules=2 skipped=0
INF ban rule hit in the replaced ruleset bytes=2280 packets=10 point=current rule=0
INF meter hit in the replaced ruleset bytes=2280 packets=10 point=current prefix=203.0.113.7/32 rule=0
INF installed ban rules declined=1 hash=96ce7fd4 point=current rules=2
WRN declined ban rule feature feature=limit-req-rate point=current reason="application-layer intent; never faked at the packet layer" rule=1
INF compiled ban rules ignored=0 reports=3 rules=2 skipped=0
INF ban rules unchanged; skipping install hash=96ce7fd4 point=current
WRN declined ban rule feature feature=limit-req-rate point=current reason="application-layer intent; never faked at the packet layer" rule=1
INF reset and exit
```

`compiled ban rules` logs every cycle's counts (the two `limit-pkt-rate` Reports
group into one ban rule, hence `reports=3 rules=2`), with the `ignored`
count always present - zero included; each ignored Report logs once per
cycle at debug level as `DBG ignored report penalty=… rule=… target=…`
(deliberate filtering, distinct from a skipped Report's warning);
`installed ban rules` a changed install with its ruleset hash and its
`declined` count; `declined ban rule feature` the lost enforcement of every
declined feature, logged each cycle; `ban rule hit in the replaced
ruleset` the nonzero counters of the rules the install replaced -
`rule=` indexes that replaced ruleset (the previous install's ban
rules), not the ruleset just installed - the ten packets the ban rule
counted since the last change; `meter hit in the replaced ruleset` the
per-prefix Meter readings behind a metered rule's total, one line per
nonzero prefix right after its rule's hit line - `prefix=` names the
effective Target prefix as the plan shows it (never an internal chain
name) and `packets`/`bytes` are that prefix's own Meter counter since
the last change (drop and reject rules carry no per-prefix lines);
`update failed; keeping last installed
rules` a failed fetch (the `error` field carries the cause);
`ban rules unchanged; skipping install` the skip-if-unchanged path;
`reset and exit` the clean shutdown. A skipped Report looks like `WRN
skipped report …` with its rule, Target and reason (see the
dry-run section); an ignored Report looks like `DBG ignored report
penalty=… rule=… target=…` with its Penalty, rule and Target (debug
level only, so hidden at the default `info` level); a declined Ban rule
logs `WRN declined ban rule feature …` each cycle; an unreachable
enforcement point logs `enforcement point unreachable; skipping for the
cycle` while the others still install.

## Cross-cutting caveats

- **TLS terminates at whatever fronts bandage.** Bandage itself serves
  plain HTTP; when a proxy fronts it with HTTPS (or mutual TLS), point
  `--url` at the proxy and use `--cacert` (and `--cert`/`--key`) as you
  would for any TLS client. There is no insecure mode.
- **A ban rule can outlive its Report by up to one update interval.**
  Expiry is rebuilt-based: a Report that expires between cycles keeps
  its ban rule until the next install. The 5-minute default bounds that
  to five minutes; a shorter `--update-interval` tightens it (1m floor).
- **The skip-if-unchanged probe is ruleset existence, not rule
  bodies.** (For nftables: table existence.) When the ruleset hash is
  unchanged and the owned ruleset exists, the install is skipped;
  tampering with rules under a surviving ruleset is not detected.
- **A crashed installer leaves its ruleset installed** until reboot or
  a manual reset (for nftables: `nft delete table inet splint`): only a
  clean exit resets what the instance owns.
