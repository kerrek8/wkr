package httpapi

import (
	"regexp"
	"strconv"
	"strings"
)

type appendixGroup struct{ organization, region, zone, subzone, area, period string }

type appendixTable struct {
	previous      string
	organizations map[string]bool
}

func organizationAlias(v string) bool {
	switch normalizeImportedReferenceName(v) {
	case "то же", "-«-", "-»-", "-″-":
		return true
	}
	return false
}

func appendixOrganizations(rows [][]string, org, number int) appendixTable {
	t := appendixTable{organizations: make(map[string]bool)}
	for _, row := range rows {
		if org >= len(row) || number >= len(row) {
			continue
		}
		if _, err := strconv.Atoi(row[number]); err != nil {
			continue
		}
		v := normalizeImportedReferenceName(row[org])
		if v != "" && !organizationAlias(v) {
			t.organizations[v] = true
		}
	}
	return t
}

func (t *appendixTable) resolveOrganization(plan *importPlan, source importSource) string {
	v := source.Raw
	if v != "" && !organizationAlias(v) {
		t.previous = v
		return v
	}
	if t.previous == "" || v == "" && len(t.organizations) != 1 {
		plan.Issues = append(plan.Issues, importIssue{Code: "needs_review", Severity: "error", Source: source, Message: "Не удалось однозначно определить организацию"})
		return ""
	}
	if v == "" {
		plan.Issues = append(plan.Issues, importIssue{Code: "inherited_organization", Severity: "warning", Source: source, Message: "Использована единственная предшествующая организация таблицы"})
	}
	return t.previous
}

func (c *importCard) group() appendixGroup {
	norm := normalizeImportedReferenceName
	return appendixGroup{norm(c.Organization), norm(c.Region), norm(c.Zone), norm(c.Subzone), norm(c.WaterBody), norm(c.CatchPeriodText)}
}

var (
	examinedPrefix = regexp.MustCompile(`(?i)^исследован(?:о|а|ы)?\s+([0-9]+)\s+экз\.?`)
	parasiteStart  = regexp.MustCompile(`([A-ZА-Я][a-zа-я]*\.?\s+[a-zа-я][a-zа-я.]+(?:\s+[a-zа-я]{2,}\.?)?)\s*[:;]?\s*(?:с\s+)?ЭИ`)
	parasiteMetric = regexp.MustCompile(`(ЭИ|ИИ|АИ|ИО|СЧ)\s*(?:[–—]|-\s+)?\s*([0-9]+(?:[.,][0-9]+)?)(?:\s*[-–]\s*([0-9]+))?`)
	muscleNegative = regexp.MustCompile(`(?i)мышц[^.;:]{0,60}(?:не обнаруж|не выяв|отсутств)`)
)

func importInteger(v string) *int32 {
	i, err := strconv.ParseInt(v, 10, 32)
	if err != nil || i < 0 {
		return nil
	}
	n := int32(i)
	return &n
}

func importDecimal(v string) *float64 {
	v = strings.ReplaceAll(v, ",", ".")
	if _, frac, ok := strings.Cut(v, "."); ok && len(frac) > 4 {
		return nil
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n < 0 || n >= 1e8 {
		return nil
	}
	return &n
}

func (f *importFinding) metrics(block string) bool {
	seen := make(map[string]bool, 5)
	for _, m := range parasiteMetric.FindAllStringSubmatch(block, -1) {
		if seen[m[1]] || m[3] != "" && m[1] != "АИ" {
			return false
		}
		seen[m[1]] = true
		v := importDecimal(m[2])
		if v == nil {
			return false
		}
		switch m[1] {
		case "ЭИ":
			if *v > 100 {
				return false
			}
			f.ExtensityPercent = v
		case "ИИ":
			f.IntensityMean = v
		case "ИО":
			f.AbundanceIndex = v
		case "СЧ":
			f.AverageNumber = v
		case "АИ":
			if m[3] == "" {
				f.AmplitudeSingle = v
				continue
			}
			f.AmplitudeMin, f.AmplitudeMax = importInteger(m[2]), importInteger(m[3])
			if f.AmplitudeMin == nil || f.AmplitudeMax == nil || *f.AmplitudeMin > *f.AmplitudeMax {
				return false
			}
		}
	}
	return len(seen) == 5
}

// A narrative is not a list of dictionary entries. Keep its full source even
// when a metric is ambiguous; never turn a statistic or status into a parasite.
func parseAppendixNarrative(plan *importPlan, sample *importSample, source importSource) bool {
	raw := source.Raw
	text := strings.Join(strings.Fields(raw), " ")
	count := examinedPrefix.FindStringSubmatch(text)
	if len(count) == 0 && !strings.Contains(text, "ЭИ") {
		return false
	}
	review := func() {
		plan.Issues = append(plan.Issues, importIssue{Code: "needs_review", Severity: "error", Message: "Требуется проверка показателей паразитологии", Source: source})
	}
	if len(count) > 0 {
		n := importInteger(count[1])
		if n == nil || sample.ExaminedCount != nil && *sample.ExaminedCount != *n {
			review()
			return true
		}
		sample.ExaminedCount = n
	}
	if muscleNegative.MatchString(text) {
		absent := true
		sample.ParasitesInMusclesAbsent = &absent
	}
	matches := parasiteStart.FindAllStringSubmatchIndex(text, -1)
	if len(matches) != strings.Count(text, "ЭИ") || len(matches) == 0 && sample.ParasitesInMusclesAbsent == nil && len(count) > 0 && len(count[0]) != len(text) {
		review()
		return true
	}
	for i, m := range matches {
		end := len(text)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		f := importFinding{Source: source, Raw: raw, Parasite: text[m[2]:m[3]]}
		before := strings.ToLower(text[:m[0]])
		muscles, other := strings.LastIndex(before, "мышц"), strings.LastIndex(before, "других орган")
		switch {
		case muscles > other:
			f.Localization = "Мышцы"
			absent := false
			sample.ParasitesInMusclesAbsent = &absent
		case other >= 0:
			f.Localization = "Другие органы"
		}
		if !f.metrics(text[m[1]-len("ЭИ") : end]) {
			review()
			return true
		}
		sample.Findings = append(sample.Findings, f)
	}
	return true
}
