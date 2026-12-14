package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxImportDocumentXMLBytes int64 = 64 * 1024 * 1024

func importTableRows(content []byte) ([][][]string, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("файл не является корректным DOCX")
	}
	var stream io.ReadCloser
	defer func() {
		if stream != nil {
			if closeErr := stream.Close(); closeErr != nil {
				slog.Error("failed to close document.xml", "error", closeErr)
			}
		}
	}()
	for _, file := range archive.File {
		if file.Name != "word/document.xml" {
			continue
		}
		stream, err = file.Open()
		if err != nil {
			return nil, fmt.Errorf("не удалось открыть document.xml")
		}
		limited := &io.LimitedReader{R: stream, N: maxImportDocumentXMLBytes + 1}
		decoder := xml.NewDecoder(limited)
		var tables [][][]string
		var table [][]string
		var row []string
		var cell strings.Builder
		var column, cellSpan int
		var cellMerge string
		activeMerges := make(map[int]string)
		nextMerges := make(map[int]string)
		inTable, inRow, inCell, inText := false, false, false, false
		for {
			token, tokenErr := decoder.Token()
			if errors.Is(tokenErr, io.EOF) {
				break
			}
			if tokenErr != nil {
				if limited.N == 0 {
					return nil, fmt.Errorf("document.xml exceeds 64 MiB")
				}
				return nil, fmt.Errorf("не удалось разобрать document.xml")
			}
			switch value := token.(type) {
			case xml.StartElement:
				switch value.Name.Local {
				case "tbl":
					inTable, table = true, nil
					activeMerges = make(map[int]string)
				case "tr":
					if inTable {
						inRow, row, column = true, nil, 0
						nextMerges = make(map[int]string)
					}
				case "tc":
					if inRow {
						inCell, cellMerge, cellSpan = true, "", 1
						cell.Reset()
					}
				case "gridSpan":
					if inCell {
						for _, attr := range value.Attr {
							if attr.Name.Local == "val" {
								if _, scanErr := fmt.Sscanf(attr.Value, "%d", &cellSpan); scanErr != nil || cellSpan < 1 || cellSpan > 16384-column {
									return nil, fmt.Errorf("некорректное объединение gridSpan")
								}
							}
						}
					}
				case "vMerge":
					if inCell {
						cellMerge = "continue"
						for _, attr := range value.Attr {
							if attr.Name.Local == "val" {
								cellMerge = attr.Value
							}
						}
						if cellMerge != "continue" && cellMerge != "restart" {
							return nil, fmt.Errorf("неизвестное значение vMerge")
						}
					}
				case "p":
					if inCell && cell.Len() > 0 {
						cell.WriteByte('\n')
					}
				case "t":
					inText = inCell
				case "tab", "br":
					if inCell {
						cell.WriteByte(' ')
					}
				}
			case xml.CharData:
				if inText {
					cell.Write([]byte(value))
				}
			case xml.EndElement:
				switch value.Name.Local {
				case "t":
					inText = false
				case "tc":
					if inCell {
						text := strings.TrimSpace(cell.String())
						for offset := range cellSpan {
							gridColumn := column + offset
							switch cellMerge {
							case "continue":
								previous, ok := activeMerges[gridColumn]
								if !ok {
									return nil, fmt.Errorf("неполное объединение vMerge")
								}
								text = previous
								nextMerges[gridColumn] = previous
							case "restart":
								nextMerges[gridColumn] = text
							}
							row = append(row, text)
						}
						column += cellSpan
						inCell = false
					}
				case "tr":
					if inRow {
						table = append(table, row)
						activeMerges = nextMerges
						inRow = false
					}
				case "tbl":
					if inTable {
						tables = append(tables, table)
						inTable = false
					}
				}
			}
		}
		if limited.N == 0 {
			return nil, fmt.Errorf("document.xml exceeds 64 MiB")
		}
		return tables, nil
	}
	return nil, fmt.Errorf("в DOCX отсутствует word/document.xml")
}

func importHeaderText(rows [][]string) string {
	var text strings.Builder
	for _, row := range rows {
		for _, cell := range row {
			text.WriteString(strings.ToLower(strings.Join(strings.Fields(cell), " ")))
			text.WriteByte(' ')
		}
	}
	return text.String()
}

func hasImportHeaderSequence(rows [][]string, required ...string) bool {
	previous := ""
	for _, row := range rows {
		current := importHeaderText([][]string{row})
		combined := previous + " " + current
		matched := true
		for _, header := range required {
			if !strings.Contains(combined, strings.ToLower(header)) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
		previous = current
	}
	return false
}

func recognizedImportForm(content []byte) (bool, error) {
	tables, err := importTableRows(content)
	if err != nil {
		return false, err
	}
	for _, table := range tables {
		if hasImportHeaderSequence(table, "№ п/п", "паразиты") ||
			hasImportHeaderSequence(table, "вид (форма) рыбы", "возраст", "вид паразита") {
			return true, nil
		}
	}
	return false, nil
}

type importSource struct {
	Table     int    `json:"table,omitempty"`
	Row       int    `json:"row,omitempty"`
	Column    int    `json:"column,omitempty"`
	Paragraph int    `json:"paragraph,omitempty"`
	Field     string `json:"field"`
	Raw       string `json:"raw"`
}

type importIssue struct {
	Code       string           `json:"code"`
	Severity   string           `json:"severity"`
	Message    string           `json:"message"`
	Source     importSource     `json:"source"`
	Candidates []map[string]any `json:"candidates,omitempty"`
}

type importPlan struct {
	Profile    string           `json:"profile"`
	Cards      []importCard     `json:"cards"`
	Issues     []importIssue    `json:"issues"`
	Candidates []map[string]any `json:"candidates"`
}

type importCard struct {
	ID                int32                   `json:"card_id,omitempty"`
	OrganizationID    int32                   `json:"organization_id,omitempty"`
	Organization      string                  `json:"organization,omitempty"`
	Region            string                  `json:"region,omitempty"`
	Zone              string                  `json:"zone,omitempty"`
	Subzone           string                  `json:"subzone,omitempty"`
	Year              int                     `json:"year,omitempty"`
	Quarter           int                     `json:"quarter,omitempty"`
	ProtocolDate      string                  `json:"protocol_date,omitempty"`
	SamplingDates     []string                `json:"sampling_dates,omitempty"`
	AnalysisDates     []string                `json:"analysis_dates,omitempty"`
	ClinicalSummary   string                  `json:"clinical_summary,omitempty"`
	Material          string                  `json:"material,omitempty"`
	ExaminedText      string                  `json:"examined_text,omitempty"`
	Title             string                  `json:"title"`
	CardNumber        string                  `json:"card_number,omitempty"`
	ResearchType      string                  `json:"research_type,omitempty"`
	WaterBody         string                  `json:"water_body,omitempty"`
	CatchPeriodText   string                  `json:"catch_period_text,omitempty"`
	CatchDateStart    string                  `json:"catch_date_start,omitempty"`
	CatchDateEnd      string                  `json:"catch_date_end,omitempty"`
	AnalysisDateStart string                  `json:"analysis_date_start,omitempty"`
	AnalysisDateEnd   string                  `json:"analysis_date_end,omitempty"`
	Sources           map[string]importSource `json:"sources,omitempty"`
	DateSources       map[string]importSource `json:"date_sources,omitempty"`
	Conclusion        string                  `json:"conclusion,omitempty"`
	Methods           []importMethod          `json:"methods"`
	Samples           []importSample          `json:"samples"`
}
type importMethod struct {
	Note   string       `json:"note,omitempty"`
	Name   string       `json:"name"`
	Source importSource `json:"source"`
}

type importSample struct {
	ID                       int32               `json:"sample_id,omitempty"`
	Date                     string              `json:"date,omitempty"`
	Parasites                string              `json:"parasites,omitempty"`
	Source                   importSource        `json:"source"`
	OriginalRow              string              `json:"original_row"`
	FishSpecies              string              `json:"fish_species,omitempty"`
	FishAge                  string              `json:"fish_age,omitempty"`
	ExaminedCount            *int32              `json:"examined_count,omitempty"`
	SampleWeightOrSize       string              `json:"sample_weight_or_size,omitempty"`
	Note                     string              `json:"note,omitempty"`
	ParasitesInMusclesAbsent *bool               `json:"parasites_in_muscles_absent,omitempty"`
	Measurements             []importMeasurement `json:"measurements"`
	Findings                 []importFinding     `json:"findings"`
}

type importMeasurement struct {
	IndicatorCode    string       `json:"indicator_code"`
	Unit             string       `json:"unit"`
	Qualifier        string       `json:"qualifier,omitempty"`
	NumericValue     *float64     `json:"numeric_value,omitempty"`
	UncertaintyValue *float64     `json:"uncertainty_value,omitempty"`
	RawDisplayValue  string       `json:"raw_display_value"`
	Source           importSource `json:"source"`
}

type importFinding struct {
	InfectedCount    *int32       `json:"infected_count,omitempty"`
	ExtensityPercent *float64     `json:"extensity_percent,omitempty"`
	IntensityMean    *float64     `json:"intensity_mean,omitempty"`
	AmplitudeMin     *int32       `json:"amplitude_min,omitempty"`
	AmplitudeMax     *int32       `json:"amplitude_max,omitempty"`
	AmplitudeSingle  *float64     `json:"amplitude_single,omitempty"`
	AbundanceIndex   *float64     `json:"abundance_index,omitempty"`
	AverageNumber    *float64     `json:"average_number,omitempty"`
	Parasite         string       `json:"parasite"`
	Localization     string       `json:"localization,omitempty"`
	Source           importSource `json:"source"`
	Raw              string       `json:"raw"`
}

func importIndicator(header string) (code, unit string, ok bool) {
	normalized := strings.ToLower(strings.Join(strings.Fields(header), " "))
	unitHeader := strings.ReplaceAll(normalized, " ", "")
	for _, indicator := range []struct {
		code, name string
	}{
		{"pb", "свинец"},
		{"cd", "кадмий"},
		{"hg", "ртуть"},
		{"as", "мышьяк"},
		{"nitrosamines", "нитрозамины"},
		{"hch", "гхцг"},
		{"ddt", "ддт"},
		{"pcb", "пхб"},
		{"cs137_134", "цезий"},
		{"sr90", "стронций"},
	} {
		codeMatch := strings.Contains(" "+normalized+" ", " "+indicator.code+" ")
		if codeMatch || strings.Contains(normalized, indicator.name) {
			unit := ""
			switch {
			case strings.Contains(unitHeader, "мг/кг"):
				unit = "мг/кг"
			case strings.Contains(unitHeader, "бк/кг"):
				unit = "Бк/кг"
			}
			return indicator.code, unit, true
		}
	}
	return "", "", false
}

func parseImportMeasurement(raw, code, unit string, source importSource) importMeasurement {
	measurement := importMeasurement{IndicatorCode: code, Unit: unit, RawDisplayValue: raw, Source: source}
	value := strings.TrimSpace(strings.ToLower(raw))
	switch {
	case value == "", value == "нет данных":
		return measurement
	case strings.HasPrefix(value, "менее"):
		measurement.Qualifier = "less_than"
		value = strings.TrimSpace(strings.TrimPrefix(value, "менее"))
	case strings.HasPrefix(value, "<"):
		measurement.Qualifier = "less_than"
		value = strings.TrimSpace(strings.TrimPrefix(value, "<"))
	case strings.HasPrefix(value, ">"):
		measurement.Qualifier = "greater_than"
		value = strings.TrimSpace(strings.TrimPrefix(value, ">"))
	case strings.Contains(value, "не обнаружено"):
		measurement.Qualifier = "not_detected"
		return measurement
	}
	parts := strings.SplitN(strings.ReplaceAll(value, "±", "+"), "+", 2)
	parsed, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(parts[0]), ",", "."), 64)
	if err != nil || !validMeasurementPrecision(parts[0]) {
		return measurement
	}
	measurement.NumericValue = &parsed
	if len(parts) == 2 {
		uncertainty, uncertaintyErr := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(parts[1]), ",", "."), 64)
		if uncertaintyErr != nil || uncertainty < 0 || !validMeasurementPrecision(parts[1]) {
			measurement.NumericValue = nil
			return measurement
		}
		measurement.UncertaintyValue = &uncertainty
	}
	return measurement
}

var validMeasurementNumber = regexp.MustCompile(`^-?[0-9]{1,12}(?:[.,][0-9]{1,6})?$`)

func validMeasurementPrecision(s string) bool {
	return validMeasurementNumber.MatchString(strings.TrimSpace(s))
}

func importAppendixField(header string) string {
	normalized := strings.ToLower(strings.Join(strings.Fields(header), " "))
	switch {
	case strings.Contains(normalized, "организац"):
		return "organization"
	case strings.Contains(normalized, "подзон"):
		return "subzone"
	case strings.Contains(normalized, "зоны"):
		return "zone"
	case strings.Contains(normalized, "район вылова"):
		return "water_body"
	case strings.Contains(normalized, "период вылова"):
		return "period"
	case strings.Contains(normalized, "паразит") && strings.Contains(normalized, "мышц"):
		return "parasites_in_muscles_absent"
	case strings.Contains(normalized, "локал") || strings.Contains(normalized, "место обнаруж") || strings.Contains(normalized, "орган обнаруж"):
		return "localization"
	case strings.Contains(normalized, "вид водных биологических ресурсов"):
		return "fish_species"
	case normalized == "вид" || (strings.Contains(normalized, "вид") && strings.Contains(normalized, "рыб")):
		return "fish_species"
	case strings.Contains(normalized, "возраст"):
		return "fish_age"
	case (strings.Contains(normalized, "колич") || strings.Contains(normalized, "число")) &&
		(strings.Contains(normalized, "экземпля") || strings.Contains(normalized, "исслед") || strings.Contains(normalized, "рыб")):
		return "examined_count"
	case strings.Contains(normalized, "масса") || strings.Contains(normalized, "вес") || strings.Contains(normalized, "размер"):
		return "sample_weight_or_size"
	case strings.Contains(normalized, "примеч"):
		return "note"
	case strings.Contains(normalized, "паразит"):
		return "parasite"
	default:
		return ""
	}
}

func parseExaminedCountNote(value string) (int32, bool) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) != 3 || fields[0] != "исследовано" {
		return 0, false
	}
	unit := strings.TrimSuffix(fields[2], ".")
	if unit != "экз" && unit != "экземпляр" && unit != "экземпляра" && unit != "экземпляров" {
		return 0, false
	}
	count, err := strconv.ParseInt(fields[1], 10, 32)
	if err != nil || count < 0 {
		return 0, false
	}
	return int32(count), true
}

func parseParasitesInMusclesAbsent(raw string) (*bool, bool) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	switch normalized {
	case "нет", "отсутствуют", "отсутствие", "не обнаружены", "не выявлены":
		value := true
		return &value, true
	case "есть", "обнаружены", "выявлены":
		value := false
		return &value, true
	}
	if strings.Contains(normalized, "паразит") && strings.Contains(normalized, "мышц") {
		switch {
		case strings.Contains(normalized, "не обнаруж"), strings.Contains(normalized, "не выявл"),
			strings.Contains(normalized, "отсутств"):
			value := true
			return &value, true
		case strings.Contains(normalized, "обнаруж"), strings.Contains(normalized, "выявл"):
			value := false
			return &value, true
		}
	}
	return nil, false
}

func parseAppendixPlan(tables [][][]string, title string) importPlan {
	plan := importPlan{
		Profile:    "appendix_a",
		Issues:     make([]importIssue, 0),
		Candidates: make([]map[string]any, 0),
	}
	groups := make(map[appendixGroup]int)
	region := ""
	for tableIndex, table := range tables {
		headerRow := -1
		numberColumn := -1
		for rowIndex, row := range table {
			for column, cell := range row {
				if strings.Contains(strings.ToLower(cell), "№ п/п") {
					headerRow, numberColumn = rowIndex, column
					break
				}
			}
			if headerRow >= 0 && rowIndex > headerRow {
				break
			}
		}
		if headerRow < 0 {
			continue
		}
		headers := make([]string, 0)
		headerStart := 0
		for rowIndex := headerStart; rowIndex <= headerRow; rowIndex++ {
			if len(headers) < len(table[rowIndex]) {
				headers = append(headers, make([]string, len(table[rowIndex])-len(headers))...)
			}
			for column, cell := range table[rowIndex] {
				if strings.TrimSpace(cell) != "" && column < len(headers) {
					headers[column] = strings.TrimSpace(headers[column] + " " + cell)
				}
			}
		}
		type indicatorColumn struct {
			code string
			unit string
		}
		indicatorColumns := make(map[int]indicatorColumn)
		indicatorCandidates := make(map[string][]int)
		for column, header := range headers {
			if code, unit, ok := importIndicator(header); ok {
				indicatorColumns[column] = indicatorColumn{code: code, unit: unit}
				indicatorCandidates[code] = append(indicatorCandidates[code], column)
			}
		}
		sampleColumns := make(map[string][]int)
		for column, header := range headers {
			if _, _, isMeasurement := importIndicator(header); isMeasurement {
				continue
			}
			if field := importAppendixField(header); field != "" {
				sampleColumns[field] = append(sampleColumns[field], column)
			}
		}
		indicatorCodes := make([]string, 0, len(indicatorCandidates))
		for code := range indicatorCandidates {
			indicatorCodes = append(indicatorCodes, code)
		}
		sort.Strings(indicatorCodes)
		var organizations appendixTable
		if columns := sampleColumns["organization"]; len(columns) > 0 {
			organizations = appendixOrganizations(table[headerRow+1:], columns[0], numberColumn)
		}
		fieldNames := make([]string, 0, len(sampleColumns))
		for field := range sampleColumns {
			fieldNames = append(fieldNames, field)
		}
		sort.Strings(fieldNames)
		for rowIndex := headerRow + 1; rowIndex < len(table); rowIndex++ {
			row := table[rowIndex]
			if numberColumn >= len(row) {
				continue
			}
			number := strings.TrimSpace(row[numberColumn])
			if _, err := strconv.Atoi(number); err != nil {
				if number != "" && len(row) > 1 && row[len(row)-1] == number && !strings.HasPrefix(number, "*") && !strings.Contains(number, "№") {
					region = number
				}
				continue
			}
			sample := importSample{
				Source:       importSource{Table: tableIndex + 1, Row: rowIndex + 1, Column: numberColumn + 1, Field: "sample.row", Raw: number},
				OriginalRow:  number,
				Measurements: make([]importMeasurement, 0, len(indicatorCodes)),
				Findings:     make([]importFinding, 0),
			}
			card := importCard{Title: title, Region: region, Methods: []importMethod{}, Sources: make(map[string]importSource)}
			for _, field := range fieldNames {
				selectedColumn, raw := -1, ""
				ambiguous := false
				for _, column := range sampleColumns[field] {
					if column >= len(row) {
						continue
					}
					candidate := strings.TrimSpace(row[column])
					if candidate == "" {
						continue
					}
					if selectedColumn < 0 {
						selectedColumn, raw = column, candidate
					} else if candidate != raw {
						ambiguous = true
					}
				}
				if ambiguous {
					plan.Issues = append(plan.Issues, importIssue{
						Code: "needs_review", Severity: "error", Message: "Неоднозначное значение поля пробы",
						Source: importSource{Table: tableIndex + 1, Row: rowIndex + 1, Field: "sample." + field},
					})
					continue
				}
				if field == "organization" {
					column := sampleColumns[field][0]
					source := importSource{Table: tableIndex + 1, Row: rowIndex + 1, Column: column + 1, Field: "card.organization", Raw: raw}
					card.Organization = organizations.resolveOrganization(&plan, source)
					card.Sources[field] = source
					continue
				}
				if selectedColumn < 0 {
					continue
				}
				source := importSource{Table: tableIndex + 1, Row: rowIndex + 1, Column: selectedColumn + 1, Field: "sample." + field, Raw: raw}
				switch field {
				case "zone", "subzone", "water_body", "period":
					source.Field = "card." + field
					card.Sources[field] = source
					switch field {
					case "zone":
						card.Zone = raw
					case "subzone":
						card.Subzone = raw
					case "water_body":
						card.WaterBody = raw
					case "period":
						card.CatchPeriodText = raw
					}
				case "fish_species":
					sample.FishSpecies = raw
				case "fish_age":
					sample.FishAge = raw
				case "sample_weight_or_size":
					sample.SampleWeightOrSize = raw
				case "note":
					sample.Note = raw
				case "examined_count":
					count, err := strconv.ParseInt(raw, 10, 32)
					if err != nil || count < 0 {
						plan.Issues = append(plan.Issues, importIssue{
							Code: "invalid_examined_count", Severity: "error", Message: "Некорректное количество исследованных экземпляров",
							Source: source,
						})
					} else {
						value := int32(count)
						sample.ExaminedCount = &value
					}
				case "parasites_in_muscles_absent":
					value, ok := parseParasitesInMusclesAbsent(raw)
					if !ok {
						plan.Issues = append(plan.Issues, importIssue{
							Code: "needs_review", Severity: "warning", Message: "Не удалось интерпретировать сведения о паразитах в мышцах",
							Source: source,
						})
					} else {
						sample.ParasitesInMusclesAbsent = value
					}
				case "parasite":
					sample.Parasites = raw
					if parseAppendixNarrative(&plan, &sample, source) {
						continue
					}
					localization := ""
					if columns := sampleColumns["localization"]; len(columns) > 0 && columns[0] < len(row) {
						localization = strings.TrimSpace(row[columns[0]])
					}
					for _, parasite := range strings.FieldsFunc(raw, func(character rune) bool {
						return character == '\n' || character == ';' || character == '；'
					}) {
						parasite = strings.TrimSpace(parasite)
						if parasite == "" || strings.EqualFold(parasite, "нет данных") ||
							strings.EqualFold(parasite, "не обнаружено") || strings.EqualFold(parasite, "нет") {
							continue
						}
						if status, ok := parseParasitesInMusclesAbsent(parasite); ok {
							sample.ParasitesInMusclesAbsent = status
							continue
						}
						if count, ok := parseExaminedCountNote(parasite); ok {
							if sample.ExaminedCount == nil {
								sample.ExaminedCount = &count
							} else if *sample.ExaminedCount != count {
								countSource := source
								countSource.Field = "sample.examined_count"
								countSource.Raw = parasite
								plan.Issues = append(plan.Issues, importIssue{
									Code: "conflicting_examined_count", Severity: "error",
									Message: "Количество исследованных экземпляров конфликтует", Source: countSource,
								})
							}
							continue
						}
						if strings.HasSuffix(parasite, ":") && strings.Contains(strings.ToLower(parasite), "паразит") {
							continue
						}
						if utf8.RuneCountInString(parasite) > 150 {
							plan.Issues = append(plan.Issues, importIssue{
								Code: "needs_review", Severity: "error",
								Message: "Длинное значение поля паразита требует ручного разбора", Source: source,
							})
							continue
						}
						sample.Findings = append(sample.Findings, importFinding{
							Parasite: parasite, Localization: localization, Source: source, Raw: raw,
						})
					}
				}
			}
			for _, code := range indicatorCodes {
				selectedColumn, raw := -1, ""
				ambiguousColumn, ambiguousRaw := 0, ""
				for _, column := range indicatorCandidates[code] {
					if column >= len(row) {
						continue
					}
					candidate := strings.TrimSpace(row[column])
					if candidate == "" {
						continue
					}
					if selectedColumn < 0 {
						selectedColumn, raw = column, candidate
					} else if candidate != raw {
						ambiguousColumn, ambiguousRaw = column, candidate
					}
				}
				if ambiguousColumn > 0 {
					plan.Issues = append(plan.Issues, importIssue{
						Code: "needs_review", Severity: "error", Message: "Неоднозначные значения одного показателя",
						Source: importSource{Table: tableIndex + 1, Row: rowIndex + 1, Column: ambiguousColumn + 1, Field: "measurement." + code, Raw: ambiguousRaw},
					})
					continue
				}
				if selectedColumn >= 0 {
					indicator := indicatorColumns[selectedColumn]
					source := importSource{Table: tableIndex + 1, Row: rowIndex + 1, Column: selectedColumn + 1, Field: "measurement." + code, Raw: raw}
					measurement := parseImportMeasurement(raw, code, indicator.unit, source)
					if measurement.NumericValue == nil && measurement.Qualifier != "not_detected" && !strings.EqualFold(raw, "нет данных") {
						severity := "warning"
						if strings.ContainsAny(raw, "0123456789±+") {
							severity = "error"
						}
						plan.Issues = append(plan.Issues, importIssue{
							Code: "unparsed_measurement", Severity: severity, Message: "Значение показателя сохранено без числовой интерпретации",
							Source: source,
						})
					}
					sample.Measurements = append(sample.Measurements, measurement)
				}
			}
			key := card.group()
			index, ok := groups[key]
			if !ok {
				index = len(plan.Cards)
				groups[key] = index
				plan.Cards = append(plan.Cards, card)
			}
			plan.Cards[index].Samples = append(plan.Cards[index].Samples, sample)
		}
	}
	return plan
}
func hasImportLetters(value string) bool {
	for _, char := range value {
		if unicode.IsLetter(char) {
			return true
		}
	}
	return false
}

var importDatePattern = regexp.MustCompile(`(?:\d{4}[./-]\d{1,2}[./-]\d{1,2}|\d{1,2}[./-]\d{1,2}[./-]\d{2,4})`)

func parseProtocolDate(value string) (time.Time, bool) {
	for _, layout := range []string{
		"02.01.2006", "2.1.2006", "02/01/2006", "2/1/2006",
		"02-01-2006", "2-1-2006", "2006-01-02", "2006.01.02",
		"2006/01/02", "02.01.06", "02/01/06", "02-01-06",
	} {
		if parsed, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func isProtocolDateValue(value string) bool {
	_, ok := parseProtocolDate(value)
	return ok
}

func parseProtocolDates(text string, card *importCard) (values map[string]string, sources map[string]importSource, issues []importIssue) {
	values = make(map[string]string)
	sources = make(map[string]importSource)
	issues = make([]importIssue, 0)
	for paragraph, line := range strings.Split(text, "\n") {
		separator := strings.IndexAny(line, ":=\t")
		if separator < 1 {
			continue
		}
		key := normalizeImportField(line[:separator])
		if !strings.Contains(key, "дата") {
			continue
		}
		prefix := ""
		switch {
		case strings.Contains(key, "вылов"), strings.Contains(key, "отбор"), strings.Contains(key, "сбора"):
			prefix = "catch_date"
		case strings.Contains(key, "анализ"), strings.Contains(key, "исслед"):
			prefix = "analysis_date"
		}
		raw := strings.TrimSpace(line[separator+1:])
		field := "card.date"
		if prefix == "" {
			issues = append(issues, importIssue{
				Code: "unmapped_protocol_date", Severity: "warning", Message: "Не определено назначение даты протокола",
				Source: importSource{Paragraph: paragraph + 1, Field: field, Raw: raw},
			})
			continue
		}
		field = "card." + prefix + "_start"
		dates := make([]string, 0, 2)
		for _, token := range importDatePattern.FindAllString(raw, -1) {
			parsed, ok := parseProtocolDate(token)
			if !ok {
				continue
			}
			normalized := parsed.Format("2006-01-02")
			if len(dates) == 0 || dates[len(dates)-1] != normalized {
				dates = append(dates, normalized)
			}
		}
		source := importSource{Paragraph: paragraph + 1, Field: field, Raw: raw}
		if len(dates) == 0 {
			if prefix == "catch_date" {
				dates = card.SamplingDates
			} else {
				dates = card.AnalysisDates
			}
		}
		if len(dates) == 0 {
			issues = append(issues, importIssue{
				Code: "unparsed_protocol_date", Severity: "warning", Message: "Дата протокола не распознана",
				Source: source,
			})
			continue
		}
		if len(dates) > 2 && len(importDatePattern.FindAllString(raw, 3)) > 2 {
			issues = append(issues, importIssue{
				Code: "multiple_protocol_dates", Severity: "warning", Message: "В поле даты найдено больше двух значений",
				Source: source,
			})
		}
		start, end := dates[0], dates[len(dates)-1]
		values[prefix+"_start"], values[prefix+"_end"] = start, end
		startSource, endSource := source, source
		endSource.Field = "card." + prefix + "_end"
		sources[prefix+"_start"], sources[prefix+"_end"] = startSource, endSource
	}
	return values, sources, issues
}

func parseImportMethods(text string) ([]importMethod, []importIssue) {
	methods := make([]importMethod, 0)
	seen := make(map[string]struct{})
	issues := make([]importIssue, 0)
	for paragraph, line := range strings.Split(text, "\n") {
		separator := strings.IndexAny(line, ":=\t")
		if separator < 1 {
			continue
		}
		key := normalizeImportField(line[:separator])
		if !strings.Contains(key, "метод") && !strings.Contains(key, "method") {
			continue
		}
		raw := strings.TrimSpace(line[separator+1:])
		methodsText, note := raw, ""
		if index := strings.Index(strings.ToLower(raw), " согласно "); index >= 0 {
			methodsText = raw[:index]
			note = strings.TrimSpace(raw[index+len(" согласно "):])
		}
		for _, candidate := range strings.FieldsFunc(methodsText, func(r rune) bool { return r == ',' || r == ';' }) {
			name := strings.TrimSpace(candidate)
			if name == "" || isProtocolDateValue(name) {
				continue
			}
			if !hasImportLetters(name) {
				issues = append(issues, importIssue{
					Code: "unparsed_method_value", Severity: "warning", Message: "Значение поля метода сохранено для проверки",
					Source: importSource{Paragraph: paragraph + 1, Field: "card.method", Raw: name},
				})
				continue
			}
			if _, duplicate := seen[name]; duplicate {
				continue
			}
			seen[name] = struct{}{}
			methods = append(methods, importMethod{
				Note:   note,
				Name:   name,
				Source: importSource{Paragraph: paragraph + 1, Field: "card.method", Raw: raw},
			})
		}
	}
	return methods, issues
}

func parseProtocolPlan(tables [][][]string, title, text string) importPlan {
	plan := importPlan{
		Profile:    "protocol",
		Cards:      []importCard{{Title: title, Methods: make([]importMethod, 0), Samples: make([]importSample, 0)}},
		Issues:     make([]importIssue, 0),
		Candidates: make([]map[string]any, 0),
	}
	card := &plan.Cards[0]
	protocolDetails(card, text)
	for tableIndex, table := range tables {
		headerRow, fishColumn, ageColumn, parasiteColumn := -1, -1, -1, -1
		for rowIndex, row := range table {
			hasFish, hasAge, hasParasite := false, false, false
			for _, cell := range row {
				normalized := strings.ToLower(strings.Join(strings.Fields(cell), " "))
				hasFish = hasFish || strings.Contains(normalized, "вид") && strings.Contains(normalized, "рыб")
				hasAge = hasAge || strings.Contains(normalized, "возраст")
				hasParasite = hasParasite || strings.Contains(normalized, "паразит")
			}
			if hasFish && hasAge && hasParasite {
				headerRow = rowIndex
			} else if headerRow >= 0 {
				break
			}
		}
		if headerRow < 0 {
			continue
		}
		headers := make([]string, 0)
		headerStart := headerRow
		if headerStart > 0 {
			headerStart--
		}
		for rowIndex := headerStart; rowIndex <= headerRow; rowIndex++ {
			if len(headers) < len(table[rowIndex]) {
				headers = append(headers, make([]string, len(table[rowIndex])-len(headers))...)
			}
			for column, cell := range table[rowIndex] {
				if strings.TrimSpace(cell) != "" && column < len(headers) {
					headers[column] = strings.TrimSpace(headers[column] + " " + cell)
				}
			}
		}
		for column, header := range headers {
			switch importAppendixField(header) {
			case "fish_species":
				fishColumn = column
			case "fish_age":
				ageColumn = column
			case "parasite":
				parasiteColumn = column
			}
		}
		if fishColumn < 0 || ageColumn < 0 {
			plan.Issues = append(plan.Issues, importIssue{
				Code: "needs_review", Severity: "error", Message: "Не удалось определить столбцы вида рыбы и возраста",
				Source: importSource{Table: tableIndex + 1, Row: headerRow + 1, Field: "sample"},
			})
			continue
		}
		date := ""
		sampleIndexes := make(map[string]int)
		findingIndexes := make(map[string]map[string]struct{})
		for rowIndex := headerRow + 1; rowIndex < len(table); rowIndex++ {
			row := table[rowIndex]
			if fishColumn >= len(row) || ageColumn >= len(row) {
				continue
			}
			fishSpecies, fishAge := strings.TrimSpace(row[fishColumn]), strings.TrimSpace(row[ageColumn])
			if days := namedDates(fishSpecies, card.Year); len(days) == 1 && fishAge == fishSpecies {
				date = days[0]
				continue
			}
			if fishSpecies == "" || fishAge == "" {
				continue
			}
			key := date + "\x00" + fishSpecies + "\x00" + fishAge
			sampleIndex, exists := sampleIndexes[key]
			if !exists {
				sampleIndex = len(card.Samples)
				sampleIndexes[key] = sampleIndex
				card.Samples = append(card.Samples, importSample{
					Source:      importSource{Table: tableIndex + 1, Row: rowIndex + 1, Column: fishColumn + 1, Field: "sample.fish_species", Raw: fishSpecies},
					Date:        date,
					OriginalRow: strconv.Itoa(rowIndex + 1), FishSpecies: fishSpecies, FishAge: fishAge,
					Measurements: make([]importMeasurement, 0), Findings: make([]importFinding, 0),
				})
				findingIndexes[key] = make(map[string]struct{})
			}
			if parasiteColumn < 0 || parasiteColumn >= len(row) {
				continue
			}
			parasite := strings.TrimSpace(row[parasiteColumn])
			if parasite == "" || parasite == "-" || parasite == "–" || parasite == "—" || strings.EqualFold(parasite, "нет данных") || strings.EqualFold(parasite, "нет") ||
				strings.EqualFold(parasite, "не обнаружено") || strings.EqualFold(parasite, "не выявлено") {
				continue
			}
			if _, duplicate := findingIndexes[key][parasite]; duplicate {
				continue
			}
			findingIndexes[key][parasite] = struct{}{}
			finding := importFinding{
				Parasite: parasite, Source: importSource{Table: tableIndex + 1, Row: rowIndex + 1, Column: parasiteColumn + 1, Field: "finding.parasite", Raw: parasite}, Raw: parasite,
			}
			sample := &card.Samples[sampleIndex]
			if !protocolStats(sample, &finding, row[parasiteColumn+1:]) {
				plan.Issues = append(plan.Issues, importIssue{Code: "needs_review", Severity: "error", Source: finding.Source, Message: "Некорректные показатели заражённости"})
				continue
			}
			sample.Findings = append(sample.Findings, finding)
		}
	}
	return plan
}

func importFieldSources(text string) map[string]importSource {
	sources := make(map[string]importSource)
	for paragraph, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		separator := strings.IndexAny(line, ":=\t")
		if separator < 1 {
			continue
		}
		key := normalizeImportField(line[:separator])
		value := strings.TrimSpace(line[separator+1:])
		if key != "" && value != "" {
			sources[key] = importSource{Paragraph: paragraph + 1, Field: key, Raw: value}
		}
	}
	return sources
}

func importTitleSource(text string) importSource {
	for paragraph, line := range strings.Split(text, "\n") {
		if title := strings.TrimSpace(line); title != "" {
			return importSource{Paragraph: paragraph + 1, Field: "card.title", Raw: title}
		}
	}
	return importSource{}
}

func importValueSource(key string, sources map[string]importSource, titleSource importSource, profile importProfile) (importSource, bool) {
	key = normalizeImportField(key)
	sourceKey := profile.mapping[key]
	if sourceKey == "" {
		sourceKey = key
	}
	sourceKey = normalizeImportField(sourceKey)
	if sourceKey == "title" || sourceKey == "card_title" || sourceKey == "название" || sourceKey == "наименование" {
		if titleSource.Raw != "" {
			titleSource.Field = "card." + key
			return titleSource, true
		}
		return importSource{}, false
	}
	source, ok := sources[sourceKey]
	if !ok && strings.HasPrefix(sourceKey, "card_") {
		source, ok = sources[strings.TrimPrefix(sourceKey, "card_")]
	} else if !ok && strings.HasPrefix(sourceKey, "sample_") {
		source, ok = sources[strings.TrimPrefix(sourceKey, "sample_")]
	}
	if ok {
		source.Field = "card." + key
	}
	return source, ok
}

func importDocumentData(content []byte, profile importProfile) (importPlan, error) {
	recognized, err := recognizedImportForm(content)
	if err != nil {
		return importPlan{}, err
	}
	if !recognized {
		return importPlan{}, fmt.Errorf("unsupported_form: неподдерживаемая форма DOCX")
	}
	tables, err := importTableRows(content)
	if err != nil {
		return importPlan{}, err
	}
	text, err := extractDocxText(content)
	if err != nil {
		return importPlan{}, err
	}
	title := ""
	for _, line := range strings.Split(text, "\n") {
		if title = strings.TrimSpace(line); title != "" {
			break
		}
	}
	if title == "" {
		return importPlan{}, fmt.Errorf("unsupported_form: в DOCX не найден заголовок")
	}
	isAppendix := false
	for _, table := range tables {
		if hasImportHeaderSequence(table, "№ п/п", "паразиты") {
			isAppendix = true
			break
		}
	}
	var plan importPlan
	if isAppendix {
		plan = parseAppendixPlan(tables, title)
	} else {
		plan = parseProtocolPlan(tables, title, text)
	}
	fields := extractImportFields(text)
	fieldSources := importFieldSources(text)
	titleSource := importTitleSource(text)
	sampleFields := map[string]string{
		"fish_species":          resolveImportValue("sample.fish_species", title, fields, profile),
		"fish_age":              resolveImportValue("sample.fish_age", title, fields, profile),
		"examined_count":        resolveImportValue("sample.examined_count", title, fields, profile),
		"sample_weight_or_size": resolveImportValue("sample.sample_weight_or_size", title, fields, profile),
		"note":                  resolveImportValue("sample.note", title, fields, profile),
	}
	hasSampleFields := false
	for _, value := range sampleFields {
		if value != "" {
			hasSampleFields = true
			break
		}
	}
	if len(plan.Cards) == 0 && isAppendix && sampleFields["fish_species"] != "" {
		plan.Cards = append(plan.Cards, importCard{
			Title: title, Methods: make([]importMethod, 0), Samples: make([]importSample, 0),
			Sources: make(map[string]importSource),
		})
	}
	if len(plan.Cards) == 0 {
		return importPlan{}, fmt.Errorf("в документе нет строк проб")
	}
	if isAppendix {
		if value := reportYear.FindString(text); value != "" {
			year, parseErr := strconv.Atoi(value)
			if parseErr != nil {
				return importPlan{}, fmt.Errorf("некорректный год отчёта: %w", parseErr)
			}
			for i := range plan.Cards {
				plan.Cards[i].Year = year
			}
		}
		if match := reportQuarter.FindStringSubmatch(text); match != nil {
			quarter, parseErr := strconv.Atoi(match[1])
			if parseErr != nil {
				return importPlan{}, fmt.Errorf("некорректный квартал отчёта: %w", parseErr)
			}
			for i := range plan.Cards {
				plan.Cards[i].Quarter = quarter
			}
		}
	}
	var methods []importMethod
	if plan.Profile == "protocol" {
		var methodIssues []importIssue
		methods, methodIssues = parseImportMethods(text)
		plan.Issues = append(plan.Issues, methodIssues...)
	}
	cardNumber := resolveImportValue("card_number", title, fields, profile)
	if len(plan.Cards) > 1 && cardNumber != "" {
		source, ok := importValueSource("card_number", fieldSources, titleSource, profile)
		if !ok {
			source = importSource{Field: "card.card_number", Raw: cardNumber}
		}
		plan.Issues = append(plan.Issues, importIssue{
			Code: "needs_review", Severity: "error", Message: "Один номер карточки указан для нескольких групп",
			Source: source,
		})
		cardNumber = ""
	}
	for cardIndex := range plan.Cards {
		card := &plan.Cards[cardIndex]
		if utf8.RuneCountInString(card.Title) > maxImportTitleRunes {
			card.Title = string([]rune(card.Title)[:maxImportTitleRunes])
		}
		if plan.Profile == "protocol" {
			card.Methods = methods
		}
		if card.Sources == nil {
			card.Sources = make(map[string]importSource)
		}
		for _, field := range []string{"card_number", "research_type", "water_body", "catch_period_text", "catch_date_start", "catch_date_end", "analysis_date_start", "analysis_date_end", "conclusion"} {
			if source, ok := importValueSource(field, fieldSources, titleSource, profile); ok && card.Sources[field] == (importSource{}) {
				card.Sources[field] = source
			}
		}
		if source, ok := importValueSource("card.title", fieldSources, titleSource, profile); ok && card.Sources["title"] == (importSource{}) {
			card.Sources["title"] = source
		}
		if card.CardNumber == "" {
			card.CardNumber = cardNumber
		}
		if card.ResearchType == "" {
			card.ResearchType = resolveImportValue("research_type", card.Title, fields, profile)
		}
		if card.WaterBody == "" {
			card.WaterBody = resolveImportValue("water_body", card.Title, fields, profile)
		}
		if card.CatchPeriodText == "" {
			card.CatchPeriodText = resolveImportValue("catch_period_text", card.Title, fields, profile)
		}
		if card.CatchDateStart == "" {
			card.CatchDateStart = resolveImportValue("catch_date_start", card.Title, fields, profile)
		}
		if card.CatchDateEnd == "" {
			card.CatchDateEnd = resolveImportValue("catch_date_end", card.Title, fields, profile)
		}
		if card.AnalysisDateStart == "" {
			card.AnalysisDateStart = resolveImportValue("analysis_date_start", card.Title, fields, profile)
		}
		if card.AnalysisDateEnd == "" {
			card.AnalysisDateEnd = resolveImportValue("analysis_date_end", card.Title, fields, profile)
		}
		if card.Conclusion == "" {
			card.Conclusion = resolveImportValue("conclusion", card.Title, fields, profile)
		}
		if plan.Profile == "protocol" {
			dateValues, dateSources, dateIssues := parseProtocolDates(text, card)
			plan.Issues = append(plan.Issues, dateIssues...)
			card.DateSources = make(map[string]importSource, len(dateSources))
			for _, field := range []string{"catch_date_start", "catch_date_end", "analysis_date_start", "analysis_date_end"} {
				value := dateValues[field]
				switch field {
				case "catch_date_start":
					if card.CatchDateStart == "" {
						card.CatchDateStart = value
					}
				case "catch_date_end":
					if card.CatchDateEnd == "" {
						card.CatchDateEnd = value
					}
				case "analysis_date_start":
					if card.AnalysisDateStart == "" {
						card.AnalysisDateStart = value
					}
				case "analysis_date_end":
					if card.AnalysisDateEnd == "" {
						card.AnalysisDateEnd = value
					}
				}
				if source, ok := dateSources[field]; ok && value != "" {
					card.DateSources[field] = source
					card.Sources[field] = source
				}
			}
		}
		if mappedTitle := resolveImportValue("card.title", card.Title, fields, profile); mappedTitle != "" {
			card.Title = mappedTitle
		}
		if utf8.RuneCountInString(card.Title) > maxImportTitleRunes {
			card.Title = string([]rune(card.Title)[:maxImportTitleRunes])
		}
		if len(card.Samples) == 0 && hasSampleFields {
			card.Samples = append(card.Samples, importSample{
				Source:       importSource{Paragraph: 1, Field: "sample", Raw: sampleFields["fish_species"]},
				Measurements: make([]importMeasurement, 0), Findings: make([]importFinding, 0),
			})
		}
		if len(plan.Cards) == 1 && len(card.Samples) == 1 {
			sample := &card.Samples[0]
			if sample.FishSpecies == "" {
				sample.FishSpecies = sampleFields["fish_species"]
			}
			if sample.FishAge == "" {
				sample.FishAge = sampleFields["fish_age"]
			}
			if sample.SampleWeightOrSize == "" {
				sample.SampleWeightOrSize = sampleFields["sample_weight_or_size"]
			}
			if sample.Note == "" {
				sample.Note = sampleFields["note"]
			}
			if sample.ExaminedCount == nil && sampleFields["examined_count"] != "" {
				count, parseErr := strconv.ParseInt(sampleFields["examined_count"], 10, 32)
				if parseErr != nil {
					plan.Issues = append(plan.Issues, importIssue{
						Code: "invalid_examined_count", Severity: "error", Message: "Некорректное количество исследованных экземпляров",
						Source: importSource{Paragraph: 1, Field: "sample.examined_count", Raw: sampleFields["examined_count"]},
					})
				} else {
					parsed := int32(count)
					sample.ExaminedCount = &parsed
				}
			}
		}
	}
	return plan, nil
}
