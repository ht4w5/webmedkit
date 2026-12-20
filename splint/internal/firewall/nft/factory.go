package nft

import (
	"encoding/csv"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	flag "github.com/spf13/pflag"
	"golang.org/x/sys/unix"

	"github.com/HT4w5/webmedkit/splint/internal/firewall"
)

// Factory is the nftables firewall driver's registration: its name,
// its --nft-* flag group, its startup validation, and the opening of
// its enforcement points. Targeting and enforcement scope are driver
// configuration, not engine flags (ADR 0012), so this factory binds
// and opens its own surface.
type Factory struct {
	// The bound flag values, resolved by Validate.
	hook                      string
	netns                     []string
	ingressFlags, egressFlags scopeFlags
	enforcePenalties          penaltyFilterFlags
	ignorePenalties           penaltyFilterFlags

	// The validated hook, enforcement scopes and Penalty filter Open
	// and the compile policy build from.
	hookValue        Hook
	ingress          Scope
	egress           Scope
	ignoredPenalties []firewall.Stance
}

// scopeFlags is one direction's bound scope flags: the flag names
// travel with the values so refused-value errors can quote them.
type scopeFlags struct {
	protos, ports, addrs          []string
	protoFlag, portFlag, addrFlag string
}

// penaltyFilterFlags is one Penalty filter flag's bound state: the
// flag name travels with the values so refused-value errors quote it.
// Its custom pflag.Value keeps an explicitly empty occurrence visible
// as an empty element instead of dropping it.
type penaltyFilterFlags struct {
	values []string
	flag   string
}

var _ firewall.Factory = (*Factory)(nil)

func NewFactory() *Factory {
	return &Factory{
		hook: string(HookInput),
		ingressFlags: scopeFlags{
			protoFlag: "--nft-ingress-l4proto", portFlag: "--nft-ingress-dport", addrFlag: "--nft-ingress-daddr",
		},
		egressFlags: scopeFlags{
			protoFlag: "--nft-egress-l4proto", portFlag: "--nft-egress-sport", addrFlag: "--nft-egress-saddr",
		},
		enforcePenalties: penaltyFilterFlags{flag: "--nft-enforce-penalties"},
		ignorePenalties:  penaltyFilterFlags{flag: "--nft-ignore-penalties"},
	}
}

// Name is the driver's registry name - the --firewall value that
// selects it.
func (f *Factory) Name() string { return "nftables" }

func (f *Factory) BindFlags(fs *flag.FlagSet) {
	fs.StringVar(&f.hook, "nft-hook", string(HookInput), "enforcement hook: input or prerouting")
	// StringArray, not StringSlice: nsfs paths are never comma lists,
	// and an empty value stays visible to the validation below.
	fs.StringArrayVar(&f.netns, "nft-netns", nil, "target network namespace nsfs path (repeatable; default: the current namespace)")
	fs.StringSliceVar(&f.ingressFlags.addrs, "nft-ingress-daddr", nil, "ingress scope destination address or prefix (comma list or repeatable; default: all)")
	fs.StringSliceVar(&f.ingressFlags.ports, "nft-ingress-dport", nil, "ingress scope destination port 1-65535 (comma list or repeatable; default: all)")
	fs.StringSliceVar(&f.ingressFlags.protos, "nft-ingress-l4proto", []string{"tcp", "udp"}, "ingress scope transport protocol: tcp or udp (comma list or repeatable)")
	fs.StringSliceVar(&f.egressFlags.addrs, "nft-egress-saddr", nil, "egress scope source address or prefix (comma list or repeatable; default: all)")
	fs.StringSliceVar(&f.egressFlags.ports, "nft-egress-sport", nil, "egress scope source port 1-65535 (comma list or repeatable; default: all)")
	fs.StringSliceVar(&f.egressFlags.protos, "nft-egress-l4proto", []string{"tcp", "udp"}, "egress scope transport protocol: tcp or udp (comma list or repeatable)")
	f.enforcePenalties.bind(fs, "penalty types enforced before merge: "+penaltyChoices+" (comma list or repeatable; default: all)")
	f.ignorePenalties.bind(fs, "penalty types ignored before merge: "+penaltyChoices+" (comma list or repeatable; default: none)")
}

func (f *Factory) Validate() error {
	hook, err := ParseHook(f.hook)
	if err != nil {
		return err
	}
	for i, path := range f.netns {
		if path == "" {
			return fmt.Errorf("netns: namespace path must not be empty (value %d)", i+1)
		}
		if slices.Contains(f.netns[:i], path) {
			return fmt.Errorf("netns: duplicate namespace path %q", path)
		}
	}
	ingress, err := parseScope(f.ingressFlags)
	if err != nil {
		return err
	}
	egress, err := parseScope(f.egressFlags)
	if err != nil {
		return err
	}
	ignored, err := f.ignorePenalties.stances()
	if err != nil {
		return err
	}
	enforced, err := f.enforcePenalties.stances()
	if err != nil {
		return err
	}
	if len(ignored) > 0 && len(enforced) > 0 {
		return fmt.Errorf("%s and %s are mutually exclusive", f.enforcePenalties.flag, f.ignorePenalties.flag)
	}
	if len(enforced) > 0 {
		ignored = complementPenalties(enforced)
	}
	f.hookValue, f.ingress, f.egress = hook, ingress, egress
	f.ignoredPenalties = ignored
	return nil
}

// IgnoredPenalties is the normalized Penalty ignore set resolved by
// Validate; nil ignores no Penalty.
func (f *Factory) IgnoredPenalties() []firewall.Stance {
	return slices.Clone(f.ignoredPenalties)
}

// penaltyStances is the closed Penalty vocabulary in canonical order.
var penaltyStances = []firewall.Stance{
	firewall.StanceDrop,
	firewall.StanceReject,
	firewall.StanceLimitPktRate,
	firewall.StanceLimitBandwidth,
	firewall.StanceLimitReqRate,
}

// penaltyChoices renders the closed vocabulary for flag help and
// refused-value errors.
var penaltyChoices = joinPenaltyChoices(penaltyStances)

func joinPenaltyChoices(stances []firewall.Stance) string {
	names := make([]string, len(stances))
	for i, s := range stances {
		names[i] = string(s)
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// bind registers the flag with fs, rendering like the other string-slice
// flags while keeping this filter's values visible to validation.
func (p *penaltyFilterFlags) bind(fs *flag.FlagSet, usage string) {
	fl := fs.VarPF(p, strings.TrimPrefix(p.flag, "--"), "", usage)
	// pflag only recognizes its built-in slice types' "[]" as a zero
	// default; mark this empty default likewise so --help adds no
	// bogus "(default [])".
	fl.DefValue = ""
}

// Set parses one occurrence as a CSV list and appends it. Unlike
// pflag's StringSlice, an empty occurrence appends an empty element so
// validation refuses it even after another occurrence was accepted.
func (p *penaltyFilterFlags) Set(val string) error {
	values := []string{""}
	if val != "" {
		parsed, err := csv.NewReader(strings.NewReader(val)).Read()
		if err != nil {
			return err
		}
		values = parsed
	}
	p.values = append(p.values, values...)
	return nil
}

// Type renders as "strings" in pflag help, like the other comma-list
// flags.
func (p *penaltyFilterFlags) Type() string { return "stringSlice" }

// String mirrors pflag's slice rendering.
func (p *penaltyFilterFlags) String() string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.Write(p.values); err != nil {
		return ""
	}
	w.Flush()
	return "[" + strings.TrimSuffix(b.String(), "\n") + "]"
}

// stances accepts the closed Penalty vocabulary's exact lowercase names
// - the report contract's five Penalty types - and returns the
// deduplicated set in canonical order. Unknown or empty values are
// refused naming the flag and the offending value.
func (p penaltyFilterFlags) stances() ([]firewall.Stance, error) {
	named := make(map[firewall.Stance]bool, len(p.values))
	for _, v := range p.values {
		s := firewall.Stance(v)
		if !slices.Contains(penaltyStances, s) {
			return nil, penaltyValueError(p.flag, v)
		}
		named[s] = true
	}
	return selectPenalties(func(s firewall.Stance) bool { return named[s] }), nil
}

// selectPenalties returns the Penalty types in canonical order for
// which keep reports true.
func selectPenalties(keep func(firewall.Stance) bool) []firewall.Stance {
	var out []firewall.Stance
	for _, s := range penaltyStances {
		if keep(s) {
			out = append(out, s)
		}
	}
	return out
}

func penaltyValueError(flagName, value string) error {
	return fmt.Errorf("%s: must be one of %s (got %q)", flagName, penaltyChoices, value)
}

// complementPenalties turns an explicit enforcement allowlist into the
// ignored set: every Penalty type the allowlist leaves out, in
// canonical order. Naming all five leaves no ignored Penalty.
func complementPenalties(allowed []firewall.Stance) []firewall.Stance {
	in := make(map[firewall.Stance]bool, len(allowed))
	for _, s := range allowed {
		in[s] = true
	}
	return selectPenalties(func(s firewall.Stance) bool { return !in[s] })
}

// parseScope resolves one direction's scope flags into its validated
// scope; refused values name their flag and the offending value.
func parseScope(flags scopeFlags) (Scope, error) {
	var scope Scope
	var err error
	if scope.L4Protos, err = parseL4Protos(flags.protoFlag, flags.protos); err != nil {
		return Scope{}, err
	}
	if scope.Ports, err = parsePorts(flags.portFlag, flags.ports); err != nil {
		return Scope{}, err
	}
	if scope.Addrs, err = parseAddrs(flags.addrFlag, flags.addrs); err != nil {
		return Scope{}, err
	}
	scope.L4Protos = dedup(scope.L4Protos)
	scope.Ports = dedup(scope.Ports)
	scope.Addrs = dedup(scope.Addrs)
	// After dedup, any overlap is ambiguous - CIDR blocks are disjoint
	// or nested - so enforcement would not match the command line.
	for i, a := range scope.Addrs {
		for _, b := range scope.Addrs[i+1:] {
			if a.Overlaps(b) {
				return Scope{}, fmt.Errorf("%s: overlapping address prefixes (got %q and %q)", flags.addrFlag, a, b)
			}
		}
	}
	return scope, nil
}

// dedup drops repeated values, keeping the first: a kernel batch
// never sees a value twice, and the operator's stated order stands.
func dedup[T comparable](values []T) []T {
	seen := make(map[T]struct{}, len(values))
	out := make([]T, 0, len(values))
	for _, v := range values {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// parseL4Protos accepts strict lowercase tcp or udp - the only
// protocols a ban rule can gate on.
func parseL4Protos(flagName string, values []string) ([]byte, error) {
	protos := make([]byte, 0, len(values))
	for _, v := range values {
		switch v {
		case "tcp":
			protos = append(protos, unix.IPPROTO_TCP)
		case "udp":
			protos = append(protos, unix.IPPROTO_UDP)
		default:
			return nil, fmt.Errorf("%s: must be tcp or udp (got %q)", flagName, v)
		}
	}
	return protos, nil
}

// parsePorts accepts exact numbers 1–65535, no ranges.
func parsePorts(flagName string, values []string) ([]uint16, error) {
	ports := make([]uint16, 0, len(values))
	for _, v := range values {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("%s: must be a number between 1 and 65535 (got %q)", flagName, v)
		}
		ports = append(ports, uint16(n))
	}
	return ports, nil
}

// parseAddrs accepts bare addresses (counting as their host
// prefixes) or prefixes.
func parseAddrs(flagName string, values []string) ([]netip.Prefix, error) {
	addrs := make([]netip.Prefix, 0, len(values))
	for _, v := range values {
		p, err := firewall.ParsePrefixOrAddr(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", flagName, err)
		}
		addrs = append(addrs, p)
	}
	return addrs, nil
}

// Open expands the configured targeting into one driver instance per
// enforcement point - one per nsfs path, the current namespace when
// none is configured. Opening is lazy: no I/O happens until a driver
// method runs, so --dry-run needs no privileges.
func (f *Factory) Open() ([]firewall.Point, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	paths := f.netns
	if len(paths) == 0 {
		paths = []string{""}
	}
	points := make([]firewall.Point, 0, len(paths))
	for _, path := range paths {
		d, err := New(Config{Hook: f.hookValue, Ingress: f.ingress, Egress: f.egress, NetNSPath: path})
		if err != nil {
			return nil, err
		}
		points = append(points, firewall.Point{Label: pointLabel(path), Driver: d})
	}
	return points, nil
}

// pointLabel is the enforcement point's opaque log label: the nsfs
// handle path, "current" for the default target. The engine logs it
// and never parses it.
func pointLabel(path string) string {
	if path == "" {
		return "current"
	}
	return path
}
