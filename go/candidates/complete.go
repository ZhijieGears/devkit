package candidates

import (
	"fmt"
	"slices"
	"strings"
)

// Incomplete lists what the decided parts' records (已选定 or 已发布) still lack (launchpad docs/platform/gears.md
// section 2.3): the five classes and the sources checked, unless the part records why it is strong enough; the fit of
// every library candidate and the roles of every one measured or used (a candidate left clearly behind gives its reason
// instead); readings exactly for the candidates measured; a reference; the delivery form when one was measured or a
// candidate in another language is chosen; the rewrite decision, with readings of the candidates passing fit when it
// is slow; why each candidate passing every case lost (out); and the Gear's load readings when it has bench/load. Read
// checks the form of what is written; a table the project provides (provided) needs none of this; parts not yet
// decided may still be incomplete, so gears:sync reads every file and gearcheck reports this.
func (f *File) Incomplete() []string {
	var out []string
	decided := false
	for _, ps := range f.Functions {
		decided = decided || slices.ContainsFunc(ps, func(p Part) bool { return p.Decided() && p.Provided == "" })
	}
	if decided && f.benchLoad && f.Load == nil {
		out = append(out, "load: no readings of the own implementation's load units: gearbench -load, one round (parts the timing gate exempts too)")
	}
	for _, name := range sortedKeys(f.Functions) {
		for _, p := range f.Functions[name] {
			if !p.Decided() {
				continue
			}
			for _, e := range p.incomplete(f.Lang) {
				out = append(out, fmt.Sprintf("%s / %s: %s", name, p.Part, e))
			}
		}
	}
	return out
}

func (p Part) incomplete(gearLang string) []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	if p.Provided != "" {
		return nil
	}
	if p.Strong == "" {
		if s := p.Search; s == nil {
			add("search: the five classes (standard, complete, used, best per language, new) and the sources checked, or strong: why the implementation is strong enough, with the numbers")
		} else {
			var missing []string
			for _, class := range sortedKeys(s.classes()) {
				if !s.classes()[class].given() {
					missing = append(missing, class)
				}
			}
			if len(missing) > 0 {
				add("search lacks %s: name the candidates found, or none", strings.Join(missing, ", "))
			}
			if len(s.Sources) == 0 {
				add("search lacks the sources checked")
			}
		}
	}
	var chosen *Candidate
	libraries, references := 0, 0
	delivered := []string{}
	for i, c := range p.Candidates {
		if c.Chosen {
			chosen = &p.Candidates[i]
		}
		if c.Form != "" {
			delivered = append(delivered, c.ListedName())
			continue
		}
		if c.Own {
			continue
		}
		libraries++
		if slices.Contains(c.Roles, "reference") {
			references++
		}
		if c.Version == "" || c.License == "" {
			add("%q lacks version or license (measured or not)", c.Name)
		}
		if c.Fit == nil {
			add("%q lacks fit: extras, released, commits, license_use, deploy, vulns (coverage when the part is per country or language)", c.Name)
		}
		measured := c.Measured() || p.measuredForm(c.Name)
		switch {
		case len(c.Roles) == 0 && !measured && c.Why == "":
			add("%q plays no role and gives no reason: measured, reference or blueprint, or why it was left clearly behind", c.Name)
		case len(c.Roles) == 0 && !measured:
		case measured && !slices.Contains(c.Roles, "measured"):
			add("%q has readings but not the role measured", c.Name)
		case !measured && slices.Contains(c.Roles, "measured"):
			add("%q has the role measured but no readings", c.Name)
		}
	}
	switch {
	case libraries > 0 && references == 0 && p.NoReference == "":
		add("no candidate has the role reference: the best fit at least serves as the reference, or no_reference says why none can run")
	case references > 0 && p.NoReference != "":
		add("no_reference is given but a candidate has the role reference")
	}
	if p.Rewrite == nil {
		add("rewrite: the condition (none, slow, cheap, flawed) and why")
	} else if chosen != nil && chosen.Own && chosen.Form == "" && p.Rewrite.Condition == "none" && libraries > 0 {
		add("the own implementation is chosen over library candidates, but rewrite gives no condition")
	}
	foreign := chosen != nil && !chosen.Own && chosen.Form == "" && chosen.Lang != gearLang
	switch {
	case p.Delivery == nil && len(delivered) > 0:
		add("delivered forms were measured (%s) but delivery does not say which form the leader takes and why", strings.Join(delivered, ", "))
	case foreign:
		add("%q is chosen in its own language %s, not the Gear's %s: choose the entry of its delivered form", chosen.Name, chosen.Lang, gearLang)
	case p.Delivery != nil && !p.hasForm(p.Delivery.Candidate, p.Delivery.Form):
		add("delivery chooses %s for %q, which has no readings in that form", p.Delivery.Form, p.Delivery.Candidate)
	}
	for _, c := range p.Candidates {
		switch {
		case c.Chosen || p.Rate || c.Out != "":
		case p.PassesFit(c):
			add("%q passes every case but out does not say why it lost: slower (on the readings, or clearly behind in speed), license, deploy, maintenance or vulns; a candidate dropped for its behaviour gets a case it fails", c.ListedName())
		}
	}
	if p.Rewrite != nil && p.Rewrite.Condition == "slow" {
		for _, c := range p.Candidates {
			if !c.Own && c.Form == "" && p.PassesFit(c) && !c.Measured() && !p.measuredForm(c.Name) {
				add("rewrite slow needs the readings of %q, which passes fit: measure it before judging it too slow", c.Name)
			}
		}
	}
	if p.Strong != "" && chosen != nil {
		passed, total, ok := cases(chosen.Cases)
		switch {
		case !ok:
			add("strong needs the cases of the chosen implementation (cases %q)", chosen.Cases)
		case p.Rate:
			for _, c := range p.Candidates {
				if n, t, ok := cases(c.Cases); ok && t == total && (n-passed)*50 > total {
					add("strong: the chosen implementation reads fewer than %q (%d against %d of %d; more than 2%% of the cases)", c.ListedName(), passed, n, total)
				}
			}
		case passed != total:
			add("strong needs the chosen implementation to pass every case (cases %q)", chosen.Cases)
		}
	}
	return out
}

func (p Part) hasForm(name, form string) bool {
	for _, c := range p.Candidates {
		if c.Form == form && c.ListedName() == name+"@"+form && c.Measured() {
			return true
		}
	}
	return false
}

func cases(s string) (passed, total int, ok bool) {
	_, err := fmt.Sscanf(s, "%d/%d", &passed, &total)
	return passed, total, err == nil && total > 0
}
