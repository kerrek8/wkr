package httpapi

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	protocolStamp = regexp.MustCompile(`(?i)протокол\s+от\s+(\d{1,2}\.\d{1,2}\.\d{4})`)
	protocolDays  = regexp.MustCompile(`(?i)^(\d{1,2}(?:\s*,\s*\d{1,2})*)\s+([а-я]+)(?:\s+(\d{4}))?\s*(?:г\.)?\.?$`)
	protocolRatio = regexp.MustCompile(`^(\d+)\s+из\s+(\d+)$`)
	reportQuarter = regexp.MustCompile(`(?i)\b([1-4])\s*(?:квартал(?:а)?|кв\.?)`)
	reportYear    = regexp.MustCompile(`\b(?:19|20)\d\d\b`)
)

func namedDates(raw string, year int) []string {
	m := protocolDays.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return nil
	}
	if m[3] != "" {
		parsedYear, err := strconv.Atoi(m[3])
		if err != nil {
			return nil
		}
		year = parsedYear
	}
	if year == 0 {
		return nil
	}
	for i, month := range strings.Fields("января февраля марта апреля мая июня июля августа сентября октября ноября декабря") {
		if !strings.EqualFold(month, m[2]) {
			continue
		}
		var days []string
		for _, v := range strings.Split(m[1], ",") {
			d, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				return nil
			}
			date := time.Date(year, time.Month(i+1), d, 0, 0, 0, 0, time.UTC)
			if date.Day() != d {
				return nil
			}
			days = append(days, date.Format(time.DateOnly))
		}
		return days
	}
	return nil
}

func protocolDetails(card *importCard, text string) {
	if m := protocolStamp.FindStringSubmatch(text); m != nil {
		if stamp, ok := parseProtocolDate(m[1]); ok {
			card.ProtocolDate = stamp.Format(time.DateOnly)
			card.Year = stamp.Year()
		}
	}
	section := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		_, v, _ := strings.Cut(line, ":")
		v = strings.TrimSpace(v)
		switch {
		case strings.HasPrefix(lower, "место отбора") && card.WaterBody == "":
			card.WaterBody = v
		case strings.HasPrefix(lower, "дата отбора"):
			card.SamplingDates = namedDates(v, card.Year)
		case strings.HasPrefix(lower, "дата анализа"):
			card.AnalysisDates = namedDates(v, card.Year)
		case strings.HasPrefix(lower, "материал для"):
			card.Material = v
		case strings.HasPrefix(lower, "количество исслед"):
			card.ExaminedText = v
		case strings.HasPrefix(lower, "результаты исслед"):
			section = "clinical"
		case strings.HasPrefix(lower, "таблица "):
			section = ""
		case strings.HasPrefix(lower, "заключение."):
			section = "conclusion"
		case strings.HasPrefix(lower, "литература"), strings.HasPrefix(lower, "список литературы"):
			section = ""
			return
		}
		switch section {
		case "clinical":
			card.ClinicalSummary = strings.TrimSpace(card.ClinicalSummary + "\n" + line)
		case "conclusion":
			card.Conclusion = strings.TrimSpace(card.Conclusion + "\n" + line)
		}
	}
}

func protocolStats(sample *importSample, f *importFinding, values []string) bool {
	for i, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || v == "–" || v == "—" || v == "-" {
			continue
		}
		switch i {
		case 0:
			m := protocolRatio.FindStringSubmatch(v)
			if m == nil {
				return false
			}
			n, d := importInteger(m[1]), importInteger(m[2])
			if n == nil || d == nil || *n > *d || sample.ExaminedCount != nil && *sample.ExaminedCount != *d {
				return false
			}
			f.InfectedCount = n
			sample.ExaminedCount = d
		case 1:
			f.IntensityMean = importDecimal(v)
			if f.IntensityMean == nil {
				return false
			}
		case 2:
			a, b, ok := strings.Cut(strings.ReplaceAll(v, "–", "-"), "-")
			if !ok {
				f.AmplitudeSingle = importDecimal(v)
				return f.AmplitudeSingle != nil
			}
			f.AmplitudeMin, f.AmplitudeMax = importInteger(strings.TrimSpace(a)), importInteger(strings.TrimSpace(b))
			if f.AmplitudeMin == nil || f.AmplitudeMax == nil || *f.AmplitudeMin > *f.AmplitudeMax {
				return false
			}
		}
	}
	return true
}
