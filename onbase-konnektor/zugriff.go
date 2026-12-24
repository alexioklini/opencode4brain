package main

// Rights per team (operator, 2026-12-23: the connector has one login, the team decides). The LLM router
// names the person's teams (identity.go), the settings say what a team may see: what OnBase itself gives
// its user groups, or document types and workflows by name. Teams add up. Whoever is in no team named
// here sees nothing. OnBase keeps its rights in tables Hyland does not document: usergroupconfig (group, document type), userglc (group, workflow),
// usergroupseckeys (security keywords of a group, see keyRule).

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type zugriffConfig struct {
	// aus: everybody who gets in sees everything. protokoll: the same, the log says what would be allowed.
	// pruefen: the teams' rights hold.
	Modus string                `json:"modus"`
	Teams map[string]teamConfig `json:"teams"`
}

type teamConfig struct {
	Gruppen       []string `json:"onbase_gruppen"`
	Dokumenttypen []string `json:"dokumenttypen"` // names, * stands for anything
	Workflows     []string `json:"workflows"`
	Alles         bool     `json:"alles"`
	FreieAbfragen bool     `json:"freie_abfragen"` // only together with alles: free SQL cannot be limited
}

const (
	zugriffOff   = "aus"
	zugriffLog   = "protokoll"
	zugriffOn    = "pruefen"
	zugriffAge   = 5 * time.Minute
	noTeam       = "The connector gives this person no access to OnBase: none of the person's teams is set up for it. Tell the user to inform IT. Do not retry."
	rightsBroken = "The connector could not read the person's rights from OnBase, so it shows nothing. Tell the user to inform IT. Do not retry."
)

func (z *zugriffConfig) check(router string) error {
	z.Modus = strings.ToLower(strings.TrimSpace(z.Modus))
	if z.Modus == "" {
		z.Modus = zugriffOff
	}
	if z.Modus != zugriffOff && z.Modus != zugriffLog && z.Modus != zugriffOn {
		return errors.New("Einstellungen: zugriff.modus ist »aus«, »protokoll« (nur mitschreiben) oder »pruefen«")
	}
	if z.Modus != zugriffOff && router == "" {
		return errors.New("Einstellungen: zugriff braucht dienst.router (wer anfragt und in welchen Teams, sagt der LLM-Router)")
	}
	if z.Modus == zugriffOn && len(z.Teams) == 0 {
		return errors.New("Einstellungen: zugriff.modus »pruefen« ohne zugriff.teams – niemand sähe etwas")
	}
	seen := map[string]bool{}
	for name, t := range z.Teams {
		k := strings.ToLower(strings.TrimSpace(name))
		if k == "" || seen[k] {
			return fmt.Errorf("Einstellungen: zugriff.teams: Team %q ist leer oder doppelt", name)
		}
		seen[k] = true
		if t.FreieAbfragen && !t.Alles {
			return fmt.Errorf("Einstellungen: zugriff.teams %q: freie_abfragen geht nur zusammen mit alles", name)
		}
		for _, p := range append(append([]string{}, t.Dokumenttypen...), t.Workflows...) {
			if _, err := path.Match(pattern(p), ""); err != nil || strings.TrimSpace(p) == "" {
				return fmt.Errorf("Einstellungen: zugriff.teams %q: %q ist kein Name", name, p)
			}
		}
	}
	return nil
}

// pattern: only * is special; [ and ? stand for themselves.
func pattern(p string) string {
	return strings.NewReplacer(`\`, `\\`, "[", `\[`, "?", `\?`, "/", "\x00").Replace(strings.ToLower(strings.TrimSpace(p)))
}

func matchesAny(name string, patterns []string) bool {
	name = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "/", "\x00")
	return slices.ContainsFunc(patterns, func(p string) bool { ok, _ := path.Match(pattern(p), name); return ok })
}

type heldRights struct {
	at  time.Time
	may rights
}

// rightsCache: the same teams have the same rights; read anew after five minutes.
type rightsCache struct {
	mu   sync.Mutex
	held map[string]heldRights
}

// teamRights: what the caller's teams may see together. named: whether any of them is set up at all.
func (s *service) teamRights(q *source, teams []string) (may rights, named bool, err error) {
	var mine []teamConfig
	var names []string
	for name, t := range s.cfg.Zugriff.Teams {
		if slices.ContainsFunc(teams, func(x string) bool { return strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(name)) }) {
			mine, names = append(mine, t), append(names, strings.ToLower(strings.TrimSpace(name)))
		}
	}
	if len(mine) == 0 {
		return rights{limited: true}, false, nil
	}
	sort.Strings(names)
	key := strings.Join(names, "\n")
	s.held.mu.Lock()
	h, ok := s.held.held[key]
	s.held.mu.Unlock()
	if ok && time.Since(h.at) < zugriffAge {
		return h.may, true, nil
	}
	may = rights{limited: true}
	var groups, types, flows []string
	for _, t := range mine {
		if t.Alles {
			may.limited = false
			may.free = may.free || t.FreieAbfragen
		}
		groups, types, flows = append(groups, t.Gruppen...), append(types, t.Dokumenttypen...), append(flows, t.Workflows...)
	}
	if may.limited {
		if may, err = q.rightsOf(groups, types, flows, s.log.Printf); err != nil {
			return rights{limited: true}, true, err
		}
	} else {
		may.closed = !may.free
	}
	s.held.mu.Lock()
	if s.held.held == nil || len(s.held.held) > 1000 {
		s.held.held = map[string]heldRights{}
	}
	s.held.held[key] = heldRights{time.Now(), may}
	s.held.mu.Unlock()
	return may, true, nil
}

// rightsOf reads the numbers of the document types and workflows; any query that fails ends in an error, never in more.
func (s *source) rightsOf(groups, types, flows []string, say func(string, ...any)) (may rights, err error) {
	may.limited = true
	numbers := func(sql string) (map[int64]string, error) {
		r, err := s.run(sql, nil, 100000)
		if err == nil && r.more {
			err = errors.New("too many rows")
		}
		out := map[int64]string{}
		for _, row := range r.rows {
			name := ""
			if len(row) > 1 {
				name = strings.TrimSpace(str(row[1]))
			}
			out[toInt(row[0])] = name
		}
		return out, err
	}
	d, w, fromGroups, where := map[int64]bool{}, map[int64]bool{}, map[int64]bool{}, ""
	if len(groups) > 0 {
		all, err := numbers(fmt.Sprintf("SELECT g.usergroupnum, RTRIM(g.usergroupname) FROM %s.usergroup g", s.schema()))
		if err != nil {
			return rights{limited: true}, err
		}
		keys, err := s.run(fmt.Sprintf("SELECT k.usergroupnum, k.keytypenum, RTRIM(k.keyvaluechar), k.seckeywordflag FROM %s.usergroupseckeys k ORDER BY k.usergroupnum, k.keytypenum", s.schema()), nil, 10000)
		if err != nil {
			return rights{limited: true}, err
		}
		if keys.more {
			return rights{limited: true}, errors.New("too many security keywords")
		}
		var nums []int64
		for _, want := range groups {
			found := false
			for n, name := range all {
				if !strings.EqualFold(name, strings.TrimSpace(want)) {
					continue
				}
				found = true
				nums = append(nums, n)
			}
			if !found {
				say("zugriff: OnBase-Gruppe %q gibt es nicht", want)
			}
		}
		if len(nums) > 0 {
			slices.Sort(nums)
			if where, err = s.keyRule(keys, nums); err != nil {
				return rights{limited: true}, err
			}
			for _, x := range []struct {
				into map[int64]bool
				sql  string
			}{
				{fromGroups, "SELECT DISTINCT c.itemtypenum FROM %[1]s.usergroupconfig c JOIN %[1]s.doctype t ON t.itemtypenum = c.itemtypenum WHERE %[2]s"},
				{w, "SELECT DISTINCT c.lcnum FROM %[1]s.userglc c JOIN %[1]s.lifecycle l ON l.lcnum = c.lcnum WHERE %[2]s"},
			} {
				got, err := numbers(fmt.Sprintf(x.sql, s.schema(), inList("c.usergroupnum", nums)))
				if err != nil {
					return rights{limited: true}, err
				}
				for n := range got {
					x.into[n] = true
				}
			}
		}
	}
	for _, x := range []struct {
		names []string
		into  map[int64]bool
		sql   string
		what  string
	}{
		{types, d, "SELECT t.itemtypenum, RTRIM(t.itemtypename) FROM %s.doctype t", "Dokumenttyp"},
		{flows, w, "SELECT l.lcnum, RTRIM(l.lifecyclename) FROM %s.lifecycle l", "Workflow"},
	} {
		if len(x.names) == 0 {
			continue
		}
		all, err := numbers(fmt.Sprintf(x.sql, s.schema()))
		if err != nil {
			return rights{limited: true}, err
		}
		for _, p := range x.names {
			hit := false
			for n, name := range all {
				if matchesAny(name, []string{p}) {
					x.into[n], hit = true, true
				}
			}
			if !hit {
				say("zugriff: %s %q gibt es nicht", x.what, p)
			}
		}
	}
	list := func(m map[int64]bool) []int64 {
		out := make([]int64, 0, len(m))
		for n := range m {
			out = append(out, n)
		}
		slices.Sort(out)
		return out
	}
	if where != "" {
		may.keyed = []keyedTypes{{list(fromGroups), where}}
	} else {
		for n := range fromGroups {
			d[n] = true
		}
	}
	may.doctypes, may.workflows = list(d), list(w)
	return may, nil
}

// keyRule: the condition the groups' security keywords put on every document they give (%[1]s: its number).
// Hyland knows two: Equal (only documents with the value; several values of one keyword are alternatives,
// different keywords must all match) and Not Equal (all but those with the value). The restrictions of
// several groups add up. seckeywordflag 0 is taken for Equal, 1 for Not Equal; that is an assumption until it
// is compared with OnBase's client, anything else is an error, and so no rights.
func (s *source) keyRule(keys result, groups []int64) (string, error) {
	equal, not, order := map[int64][]string{}, map[int64][]string{}, []int64{}
	for _, row := range keys.rows {
		if len(row) < 4 || !slices.Contains(groups, toInt(row[0])) {
			continue
		}
		num, value, flag := toInt(row[1]), strings.TrimSpace(str(row[2])), toInt(row[3])
		if value == "" || row[3] == nil || (flag != 0 && flag != 1) {
			return "", fmt.Errorf("security keyword %d of group %d: value or seckeywordflag %v not understood", num, toInt(row[0]), row[3])
		}
		if !slices.Contains(order, num) {
			order = append(order, num)
		}
		if flag == 0 {
			equal[num] = append(equal[num], value)
		} else {
			not[num] = append(not[num], value)
		}
	}
	if len(order) > 0 && len(s.layout().keywordTables) == 0 { // where the values lie must be known, or a document slips through
		return "", errors.New("the keyword tables could not be read")
	}
	var parts []string
	for _, num := range order {
		k, err := s.keyword(strconv.FormatInt(num, 10))
		if err != nil {
			return "", err
		}
		if !k.isText() {
			return "", fmt.Errorf("security keyword %d is no text", num)
		}
		places, err := k.places(s.schema())
		if err != nil {
			return "", err
		}
		has := func(values []string) string {
			quoted := make([]string, len(values))
			for i, v := range values { // from OnBase's own configuration, as a literal: rights take no parameters
				quoted[i] = "N'" + strings.ReplaceAll(v, "'", "''") + "'"
			}
			var any []string
			for _, p := range places {
				any = append(any, fmt.Sprintf("EXISTS (SELECT 1 FROM %s WHERE %s = %%[1]s AND %s IN (%s))", p.from, p.item, p.value, strings.Join(quoted, ", ")))
			}
			return "(" + strings.Join(any, " OR ") + ")"
		}
		if v := equal[num]; len(v) > 0 {
			parts = append(parts, has(v))
		}
		if v := not[num]; len(v) > 0 {
			parts = append(parts, "NOT "+has(v))
		}
	}
	return strings.Join(parts, " AND "), nil
}

// limit puts the teams' rights on a source just opened.
func (s *service) limit(src *source, who caller) error {
	mode := s.cfg.Zugriff.Modus
	if mode == zugriffOff || mode == "" {
		return nil
	}
	may, named, err := s.teamRights(src, who.teams)
	if err != nil {
		s.log.Printf("zugriff: Rechte nicht lesbar: %v", err)
	}
	if mode == zugriffLog {
		switch {
		case err != nil:
		case !named:
			s.log.Printf("zugriff (nur Protokoll): %s hätte keinen Zugriff, kein Team zugeordnet", who.label())
		case may.limited:
			s.log.Printf("zugriff (nur Protokoll): %s hätte %d Dokumenttypen und %d Workflows", who.label(), len(may.types()), len(may.workflows))
		default:
			s.log.Printf("zugriff (nur Protokoll): %s hätte alles", who.label())
		}
		return nil
	}
	if err != nil {
		return loginError{rightsBroken}
	}
	if !named {
		s.log.Printf("zugriff: %s hat kein zugeordnetes Team", who.label())
		return loginError{noTeam}
	}
	src.may = may
	return nil
}
