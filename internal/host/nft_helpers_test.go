package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// nftSet is one set of a fake nftables table.
type nftSet struct {
	typ   string
	flags []string
	size  int
	elems []string
}

// nftChain is one base chain of a fake nftables table; rules are the
// payload's rule lines.
type nftChain struct {
	typ, hook, policy string
	prio              int
	rules             []string
}

type nftTableState struct {
	sets      map[string]*nftSet
	chains    map[string]*nftChain
	setOrder  []string
	chainOrd  []string
	tableName string
	family    string
}

// fakeNFT is a kernel with nf_tables: `nft -f -` applies manade's payload
// syntax to in-memory tables as one transaction, and `nft -j list ruleset`
// lists them in nft's JSON form.
type fakeNFT struct {
	tables   map[string]*nftTableState
	fail     map[string]error
	failOnce map[string]error
	packets  map[string]uint64
	ran      []string
	files    []string
	mu       sync.Mutex
	rawOff   bool
	nat6     bool
}

// newFakeNFT has the raw table; nat6 adds ip6tables' nat table.
func newFakeNFT(nat6 bool) *fakeNFT {
	return &fakeNFT{tables: map[string]*nftTableState{}, fail: map[string]error{}, failOnce: map[string]error{}, packets: map[string]uint64{}, nat6: nat6}
}

func (f *fakeNFT) run(_ context.Context, stdin []byte, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.ran = append(f.ran, line)
	for k, err := range f.fail {
		if strings.HasPrefix(line, k) {
			return nil, err
		}
	}
	for k, err := range f.failOnce {
		if strings.HasPrefix(line, k) {
			delete(f.failOnce, k)
			return nil, err
		}
	}
	switch line {
	case "nft list tables", "nft -c -f -":
		return nil, nil
	case "nft -f -":
		if err := f.apply(string(stdin)); err != nil {
			return nil, err
		}
		f.files = append(f.files, string(stdin))
		return nil, nil
	case "nft -j list ruleset":
		return f.list(), nil
	case "iptables -w 30 -t raw -n -L":
		if f.rawOff {
			return nil, errors.New("iptables: can't initialize table `raw'")
		}
		return nil, nil
	case "ip6tables -w 30 -t nat -n -L":
		if !f.nat6 {
			return nil, errors.New("ip6tables: can't initialize table `nat'")
		}
		return nil, nil
	}
	return nil, fmt.Errorf("fake nft kernel: unknown command %s", line)
}

// apply runs payload on a copy of the tables and keeps the copy only when
// every line applied.
func (f *fakeNFT) apply(payload string) error {
	next := map[string]*nftTableState{}
	for k, t := range f.tables {
		next[k] = t.clone()
	}
	lines := strings.Split(payload, "\n")
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		switch {
		case l == "":
		case strings.HasPrefix(l, "table ") && strings.HasSuffix(l, " {}"):
			ensureTable(next, strings.TrimSuffix(strings.TrimPrefix(l, "table "), " {}"))
		case strings.HasPrefix(l, "delete table "):
			key := strings.TrimPrefix(l, "delete table ")
			if next[key] == nil {
				return fmt.Errorf("Error: No such file or directory; did you mean table %s?", key)
			}
			delete(next, key)
		case strings.HasPrefix(l, "table ") && strings.HasSuffix(l, " {"):
			t := ensureTable(next, strings.TrimSuffix(strings.TrimPrefix(l, "table "), " {"))
			n, err := t.block(lines[i+1:])
			if err != nil {
				return err
			}
			i += n + 1
		case strings.HasPrefix(l, "add element "), strings.HasPrefix(l, "delete element "), strings.HasPrefix(l, "flush set "):
			if err := elementOp(next, l); err != nil {
				return err
			}
		default:
			return fmt.Errorf("fake nft: unknown line %q", l)
		}
	}
	f.tables = next
	return nil
}

func ensureTable(tables map[string]*nftTableState, key string) *nftTableState {
	if t := tables[key]; t != nil {
		return t
	}
	family, name, _ := strings.Cut(key, " ")
	t := &nftTableState{family: family, tableName: name, sets: map[string]*nftSet{}, chains: map[string]*nftChain{}}
	tables[key] = t
	return t
}

func (t *nftTableState) clone() *nftTableState {
	c := &nftTableState{
		family: t.family, tableName: t.tableName, sets: map[string]*nftSet{}, chains: map[string]*nftChain{},
		setOrder: slices.Clone(t.setOrder), chainOrd: slices.Clone(t.chainOrd),
	}
	for k, s := range t.sets {
		c.sets[k] = &nftSet{typ: s.typ, flags: slices.Clone(s.flags), size: s.size, elems: slices.Clone(s.elems)}
	}
	for k, ch := range t.chains {
		c.chains[k] = &nftChain{typ: ch.typ, hook: ch.hook, policy: ch.policy, prio: ch.prio, rules: slices.Clone(ch.rules)}
	}
	return c
}

// block reads a table body up to its closing brace and answers how many
// lines it took, the brace included.
func (t *nftTableState) block(lines []string) (int, error) {
	var set *nftSet
	var chain *nftChain
	for i, raw := range lines {
		l := strings.TrimSpace(raw)
		switch {
		case l == "}" && set == nil && chain == nil:
			return i, nil
		case l == "}":
			set, chain = nil, nil
		case strings.HasPrefix(l, "set ") && strings.HasSuffix(l, " {"):
			name := strings.TrimSuffix(strings.TrimPrefix(l, "set "), " {")
			if t.sets[name] == nil {
				t.setOrder = append(t.setOrder, name)
			}
			set = &nftSet{}
			t.sets[name] = set
		case strings.HasPrefix(l, "chain ") && strings.HasSuffix(l, " {"):
			name := strings.TrimSuffix(strings.TrimPrefix(l, "chain "), " {")
			if t.chains[name] == nil {
				t.chainOrd = append(t.chainOrd, name)
			}
			chain = &nftChain{}
			t.chains[name] = chain
		case set != nil:
			if err := set.line(l); err != nil {
				return 0, err
			}
		case chain != nil && strings.HasPrefix(l, "type "):
			if err := chain.header(l); err != nil {
				return 0, err
			}
		case chain != nil:
			chain.rules = append(chain.rules, l)
		default:
			return 0, fmt.Errorf("fake nft: unknown table line %q", l)
		}
	}
	return 0, errors.New("fake nft: a table block does not close")
}

func (s *nftSet) line(l string) error {
	switch {
	case strings.HasPrefix(l, "type "):
		s.typ = strings.TrimPrefix(l, "type ")
	case strings.HasPrefix(l, "flags "):
		s.flags = strings.Split(strings.TrimPrefix(l, "flags "), ",")
	case strings.HasPrefix(l, "size "):
		n, err := strconv.Atoi(strings.TrimPrefix(l, "size "))
		if err != nil {
			return err
		}
		s.size = n
	case strings.HasPrefix(l, "elements = { ") && strings.HasSuffix(l, " }"):
		for e := range strings.SplitSeq(strings.TrimSuffix(strings.TrimPrefix(l, "elements = { "), " }"), ", ") {
			if err := s.add(e); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("fake nft: unknown set line %q", l)
	}
	return nil
}

// add adds element e, an address with an optional "timeout Ns".
func (s *nftSet) add(e string) error {
	addr, timeout, timed := strings.Cut(e, " timeout ")
	if _, err := netip.ParseAddr(addr); err != nil {
		return fmt.Errorf("fake nft: element %q: %w", e, err)
	}
	if timed && !slices.Contains(s.flags, "timeout") {
		return fmt.Errorf("Error: set without timeout flag: %q", timeout)
	}
	if s.size > 0 && len(s.elems) >= s.size && !slices.Contains(s.elems, addr) {
		return errors.New("Error: Could not process rule: Set is full")
	}
	if !slices.Contains(s.elems, addr) {
		s.elems = append(s.elems, addr)
	}
	return nil
}

func (c *nftChain) header(l string) error {
	_, err := fmt.Sscanf(l, "type %s hook %s priority", &c.typ, &c.hook)
	if err != nil {
		return fmt.Errorf("fake nft: chain header %q: %w", l, err)
	}
	_, prio, _ := strings.Cut(l, "priority ")
	prio, _, _ = strings.Cut(prio, ";")
	if prio == "srcnat" {
		prio = "100"
	}
	if c.prio, err = strconv.Atoi(prio); err != nil {
		return fmt.Errorf("fake nft: chain priority %q: %w", l, err)
	}
	c.policy = strings.TrimSuffix(l[strings.Index(l, "policy ")+len("policy "):], ";")
	return nil
}

// elementOp applies one add element, delete element or flush set line.
func elementOp(tables map[string]*nftTableState, l string) error {
	fs := strings.Fields(l)
	op, at := fs[0], 2
	if len(fs) < at+3 {
		return fmt.Errorf("fake nft: %q", l)
	}
	t := tables[fs[at]+" "+fs[at+1]]
	if t == nil {
		return fmt.Errorf("Error: No such file or directory: table %s %s", fs[at], fs[at+1])
	}
	s := t.sets[fs[at+2]]
	if s == nil {
		return fmt.Errorf("Error: No such file or directory: set %s", fs[at+2])
	}
	if op == "flush" {
		s.elems = nil
		return nil
	}
	_, body, ok := strings.Cut(l, "{ ")
	body, _, ok2 := strings.Cut(body, " }")
	if !ok || !ok2 {
		return fmt.Errorf("fake nft: %q", l)
	}
	if op == "add" {
		return s.add(body)
	}
	addr, _, _ := strings.Cut(body, " timeout ")
	i := slices.Index(s.elems, addr)
	if i < 0 {
		return fmt.Errorf("Error: Could not process rule: No such file or directory: element %s", addr)
	}
	s.elems = slices.Delete(s.elems, i, i+1)
	return nil
}

// list answers the tables as `nft -j list ruleset` lists them.
func (f *fakeNFT) list() []byte {
	objs := []map[string]any{{"metainfo": map[string]any{"version": "1.1.6", "json_schema_version": 1}}}
	for _, key := range slices.Sorted(maps.Keys(f.tables)) {
		t := f.tables[key]
		hdr := func(m map[string]any) map[string]any { m["family"], m["table"] = t.family, t.tableName; return m }
		objs = append(objs, map[string]any{"table": map[string]any{"family": t.family, "name": t.tableName}})
		for _, n := range t.chainOrd {
			c := t.chains[n]
			objs = append(objs, map[string]any{"chain": hdr(map[string]any{"name": n, "type": c.typ, "hook": c.hook, "prio": c.prio, "policy": c.policy})})
		}
		for _, n := range t.setOrder {
			s := t.sets[n]
			m := hdr(map[string]any{"name": n, "type": s.typ})
			if len(s.flags) == 1 {
				m["flags"] = s.flags[0]
			} else if len(s.flags) > 1 {
				m["flags"] = s.flags
			}
			if s.size > 0 {
				m["size"] = s.size
			}
			if len(s.elems) > 0 {
				m["elem"] = s.elems
			}
			objs = append(objs, map[string]any{"set": m})
		}
		for _, n := range t.chainOrd {
			for _, r := range t.chains[n].rules {
				objs = append(objs, map[string]any{"rule": hdr(map[string]any{"chain": n, "expr": f.exprs(r)})})
			}
		}
	}
	b, err := json.Marshal(map[string]any{"nftables": objs})
	if err != nil {
		panic(err)
	}
	return b
}

// edit changes the tables from outside, as a job or the daemon would.
func (f *fakeNFT) edit(fn func(tables map[string]*nftTableState)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f.tables)
}

// exprs answers rule line r as nft's JSON expressions; a counter lists
// the packets f.packets holds for r.
func (f *fakeNFT) exprs(r string) []map[string]any {
	toks := nftTokens(r)
	var out []map[string]any
	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		var left map[string]any
		switch tok {
		case "counter":
			out = append(out, map[string]any{"counter": map[string]any{"packets": f.packets[r], "bytes": 0}})
			continue
		case "accept", "drop", "masquerade":
			out = append(out, map[string]any{tok: nil})
			continue
		case "reject": // with <type> <code>
			out = append(out, map[string]any{tok: map[string]any{"type": toks[i+2], "expr": toks[i+3]}})
			i += 3
			continue
		case "iifname", "oifname":
			left = map[string]any{"meta": map[string]any{"key": tok}}
		case "meta":
			i++
			left = map[string]any{"meta": map[string]any{"key": toks[i]}}
		case "ct":
			i++
			left = map[string]any{"ct": map[string]any{"key": toks[i]}}
		default:
			i++
			left = map[string]any{"payload": map[string]any{"protocol": tok, "field": toks[i]}}
		}
		op := "=="
		if toks[i+1] == "!=" {
			op = "!="
			i++
		}
		i++
		out = append(out, map[string]any{"match": map[string]any{"left": left, "op": op, "right": nftValue(toks[i])}})
	}
	return out
}

// nftTokens splits a rule line on spaces, keeping a braced list one token.
func nftTokens(r string) []string {
	var toks []string
	for r = strings.TrimSpace(r); r != ""; r = strings.TrimSpace(r) {
		if strings.HasPrefix(r, "{ ") {
			end := strings.Index(r, " }")
			toks = append(toks, r[:end+2])
			r = r[end+2:]
			continue
		}
		tok, rest, _ := strings.Cut(r, " ")
		toks = append(toks, tok)
		r = rest
	}
	return toks
}

func nftValue(tok string) any {
	if inner, ok := strings.CutPrefix(tok, "{ "); ok {
		var items []any
		for it := range strings.SplitSeq(strings.TrimSuffix(inner, " }"), ", ") {
			items = append(items, nftElem(it))
		}
		return map[string]any{"set": items}
	}
	if strings.Contains(tok, ",") && !strings.HasPrefix(tok, "\"") {
		var words []any
		for w := range strings.SplitSeq(tok, ",") {
			words = append(words, w)
		}
		return words
	}
	return nftElem(tok)
}

func nftElem(s string) any {
	if q, err := strconv.Unquote(s); err == nil {
		return q
	}
	if n, err := strconv.ParseUint(s, 0, 64); err == nil {
		return n
	}
	if p, err := netip.ParsePrefix(s); err == nil {
		return map[string]any{"prefix": map[string]any{"addr": p.Addr().String(), "len": p.Bits()}}
	}
	if lo, hi, ok := strings.Cut(s, "-"); ok {
		l, lerr := strconv.ParseUint(lo, 10, 64)
		h, herr := strconv.ParseUint(hi, 10, 64)
		if lerr == nil && herr == nil {
			return map[string]any{"range": []any{l, h}}
		}
	}
	return s
}

// isRuleLoad reports whether a command is a whole rule load, an
// `nft -f -` payload that declares chains.
func isRuleLoad(stdin []byte, name string) bool {
	return name == "nft" && strings.Contains(string(stdin), "chain ")
}

// commands answers every command f ran, in order.
func (f *fakeNFT) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.ran)
}

// payloads answers every `nft -f -` payload f applied, in order.
func (f *fakeNFT) payloads() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.files)
}

// chain answers the rule lines of chain name in manade's inet table.
func (f *fakeNFT) chain(name string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t := f.tables["inet manade"]; t != nil && t.chains[name] != nil {
		return slices.Clone(t.chains[name].rules)
	}
	return nil
}

// set answers the elements of set name in manade's inet table.
func (f *fakeNFT) set(name string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t := f.tables["inet manade"]; t != nil && t.sets[name] != nil {
		return slices.Clone(t.sets[name].elems)
	}
	return nil
}

// save answers the tables as `nft -j list ruleset` lists them.
func (f *fakeNFT) save() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.list()
}
