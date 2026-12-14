package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const maxDocumentTemplateXMLBytes = 16 << 20

type docxTemplateRows map[string][]map[string]string

type docxTemplateToken struct {
	start     int
	end       int
	key       string
	section   string
	open      bool
	isSection bool
}

type docxTableRowSpan struct {
	start int
	end   int
}

var documentTemplateFields = map[string]map[string]struct{}{
	templateTypeProtocol: fieldSet(`
		card.title card.card_number card.protocol_date card.research_type card.water_body card.catch_date_start card.catch_date_end
		card.analysis_date_start card.analysis_date_end card.methods card.findings card.conclusion card.references card.notes
		card.responsible_person card.copy_count
		organization.name organization.full_name organization.short_name organization.branch organization.department
		organization.department_continuation organization.address organization.position
		samples.fish_species samples.examined_count samples.parasitology samples.parasitology_summary samples.parasitology_table_title
		sample.date sample.fish_species sample.age sample.parasitology sample.finding.parasite sample.finding.prevalence
		sample.finding.intensity sample.finding.abundance sample.finding.id sample.finding.code sample.finding.localization_id
		sample.finding.localization sample.finding.infected_count sample.finding.extensity_percent sample.finding.intensity_mean
		sample.finding.amplitude_min sample.finding.amplitude_max sample.finding.abundance_index sample.finding.average_number
		finding.id finding.code finding.parasite finding.localization_id finding.localization finding.infected_count
		finding.extensity_percent finding.intensity_mean finding.amplitude_min finding.amplitude_max finding.abundance_index finding.average_number
	`),
	templateTypeAppendixA: fieldSet(`
		card.title card.card_number card.report_title card.year card.quarter
		organization.name organization.city region.name row.number
		sample.zone sample.subzone sample.catch_area sample.catch_period sample.fish_species sample.parasitology
	`),
}

func fieldSet(fields string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, field := range strings.Fields(fields) {
		set[field] = struct{}{}
	}
	return set
}

func (projection documentProjection) templateRows() docxTemplateRows {
	rows := make(docxTemplateRows, 2)
	for sampleIndex, sample := range projection.Samples {
		sampleValues := sample.templateValues(sampleIndex + 1)
		rows["samples"] = append(rows["samples"], sampleValues)
		for _, finding := range sample.Findings {
			findingValues := sample.templateValues(sampleIndex + 1)
			setFindingTemplateValues(findingValues, finding)
			rows["findings"] = append(rows["findings"], findingValues)
		}
	}
	return rows
}

func (sample documentSampleProjection) templateValues(rowNumber int) map[string]string {
	values := make(map[string]string, 16+len(sample.Measurements))
	fields := map[string]string{
		"id": strconv.Itoa(int(sample.ID)), "fish_species": sample.FishSpecies, "fish_species_code": sample.FishCode,
		"fish_age": sample.FishAge, "examined_count": sample.ExaminedCount, "sample_weight_or_size": sample.Weight,
		"note": sample.Note, "sanitary_status": sample.Sanitary,
	}
	for key, value := range fields {
		setDocumentValue(values, "sample", key, value)
	}
	setDocumentValue(values, "row", "number", strconv.Itoa(rowNumber))

	parasites := make([]string, 0, len(sample.Findings))
	for _, finding := range sample.Findings {
		if finding.Name != "" {
			parasites = append(parasites, finding.Name)
		}
	}
	setDocumentValue(values, "sample", "parasitology", strings.Join(parasites, ", "))
	if len(sample.Findings) > 0 {
		setFindingTemplateValues(values, sample.Findings[0])
	}
	for _, measurement := range sample.Measurements {
		value := measurement.RawDisplayValue
		if value == "" {
			value = measurement.NumericValue
		}
		if value == "" {
			value = measurement.TextValue
		}
		if value == "" {
			value = measurement.BooleanValue
		}
		if measurement.Code != "" {
			setDocumentValue(values, "sample.measurements", measurement.Code, value)
		}
	}
	return values
}

func setFindingTemplateValues(values map[string]string, finding documentFindingProjection) {
	fields := map[string]string{
		"id": strconv.Itoa(int(finding.ID)), "code": finding.Code, "parasite": finding.Name,
		"localization_id": finding.LocalizationID, "localization": finding.Localization,
		"infected_count": finding.InfectedCount, "extensity_percent": finding.ExtensityPercent,
		"intensity_mean": finding.IntensityMean, "amplitude_min": finding.AmplitudeMin,
		"amplitude_max": finding.AmplitudeMax, "abundance_index": finding.AbundanceIndex,
		"average_number": finding.AverageNumber,
	}
	for key, value := range fields {
		setDocumentValue(values, "finding", key, value)
		setDocumentValue(values, "sample.finding", key, value)
	}
	setDocumentValue(values, "sample.finding", "prevalence", finding.ExtensityPercent)
	setDocumentValue(values, "sample.finding", "intensity", finding.IntensityMean)
	setDocumentValue(values, "sample.finding", "abundance", finding.AbundanceIndex)
}

func validateDocumentTemplate(content []byte, templateType string) error {
	if !isSupportedDocumentTemplateType(templateType) {
		return fmt.Errorf("unsupported document template type %q", templateType)
	}
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return fmt.Errorf("invalid DOCX archive: %w", err)
	}

	foundDocument := false
	var totalXMLBytes int64
	placeholderCount := 0
	for _, file := range archive.File {
		if !strings.HasPrefix(file.Name, "word/") || !strings.HasSuffix(strings.ToLower(file.Name), ".xml") {
			continue
		}
		if file.Name == "word/document.xml" {
			if foundDocument {
				return fmt.Errorf("DOCX contains duplicate main documents")
			}
			foundDocument = true
		}
		if int64(file.UncompressedSize64) > maxDocumentTemplateXMLBytes || totalXMLBytes+int64(file.UncompressedSize64) > 2*maxDocumentTemplateXMLBytes {
			return fmt.Errorf("DOCX template XML exceeds the validation limit")
		}
		stream, err := file.Open()
		if err != nil {
			return fmt.Errorf("open DOCX part %q: %w", file.Name, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, maxDocumentTemplateXMLBytes+1))
		closeErr := stream.Close()
		if readErr != nil {
			return fmt.Errorf("read DOCX part %q: %w", file.Name, readErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close DOCX part %q: %w", file.Name, closeErr)
		}
		if len(data) > maxDocumentTemplateXMLBytes {
			return fmt.Errorf("DOCX template XML exceeds the validation limit")
		}
		totalXMLBytes += int64(len(data))
		if err := validateXML(data); err != nil {
			return fmt.Errorf("invalid XML in DOCX part %q: %w", file.Name, err)
		}
		tokens, err := scanDocxTemplateTokens(string(data))
		if err != nil {
			return fmt.Errorf("invalid placeholder in DOCX part %q: %w", file.Name, err)
		}
		placeholderCount += len(tokens)
		for _, token := range tokens {
			if token.isSection {
				if file.Name != "word/document.xml" || !isAllowedDocumentSection(templateType, token.section) {
					return fmt.Errorf("unsupported repeated-row section %q", token.section)
				}
				continue
			}
			if !isAllowedDocumentField(templateType, token.key) {
				return fmt.Errorf("unsupported placeholder %q for %s", token.key, templateType)
			}
		}
		if file.Name == "word/document.xml" {
			if err := validateDocumentRepeatRows(string(data), tokens); err != nil {
				return err
			}
		}
	}
	if !foundDocument {
		return fmt.Errorf("DOCX is missing word/document.xml")
	}
	if placeholderCount == 0 {
		return fmt.Errorf("DOCX template has no supported placeholders")
	}
	return nil
}

func validateXML(data []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	depth, roots := 0, 0
	for {
		token, err := decoder.Token()
		if err != nil {
			if err == io.EOF {
				if roots != 1 || depth != 0 {
					return fmt.Errorf("XML must contain exactly one complete root element")
				}
				return nil
			}
			return err
		}
		switch token.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
				if roots > 1 {
					return fmt.Errorf("XML contains multiple root elements")
				}
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
}

func scanDocxTemplateTokens(text string) ([]docxTemplateToken, error) {
	var tokens []docxTemplateToken
	for position := 0; position < len(text); {
		opener, closer := "", ""
		switch {
		case strings.HasPrefix(text[position:], "{{"):
			opener, closer = "{{", "}}"
		case strings.HasPrefix(text[position:], "${"):
			opener, closer = "${", "}"
		case strings.HasPrefix(text[position:], "<<"):
			opener, closer = "<<", ">>"
		}
		if opener == "" {
			position++
			continue
		}
		end := strings.Index(text[position+len(opener):], closer)
		if end < 0 {
			return nil, fmt.Errorf("unclosed token at byte %d", position)
		}
		end += position + len(opener)
		tokenEnd := end + len(closer)
		if !isInsideWordText(text, position, tokenEnd) {
			return nil, fmt.Errorf("token at byte %d must be contained in one w:t text node", position)
		}
		raw := strings.TrimSpace(text[position+len(opener) : end])
		if raw == "" {
			return nil, fmt.Errorf("empty placeholder at byte %d", position)
		}
		token := docxTemplateToken{start: position, end: tokenEnd}
		if strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "/") {
			if opener != "{{" {
				return nil, fmt.Errorf("repeated-row markers must use double braces")
			}
			token.isSection = true
			token.open = strings.HasPrefix(raw, "#")
			token.section = strings.ToLower(strings.TrimSpace(raw[1:]))
			if !isIdentifier(token.section) {
				return nil, fmt.Errorf("invalid repeated-row marker %q", raw)
			}
		} else {
			token.key = strings.ToLower(raw)
			if !isDocumentPlaceholderKey(token.key) {
				return nil, fmt.Errorf("invalid placeholder name %q", raw)
			}
		}
		tokens = append(tokens, token)
		position = tokenEnd
	}
	return tokens, nil
}

func isInsideWordText(text string, start, end int) bool {
	open := strings.LastIndex(text[:start], "<w:t")
	if open < 0 {
		return false
	}
	nameEnd := open + len("<w:t")
	if nameEnd < len(text) && text[nameEnd] != '>' && text[nameEnd] != ' ' && text[nameEnd] != '\t' && text[nameEnd] != '\n' && text[nameEnd] != '\r' {
		return false
	}
	openEndOffset := strings.IndexByte(text[open:], '>')
	if openEndOffset < 0 || open+openEndOffset >= start {
		return false
	}
	close := strings.Index(text[start:], "</w:t>")
	return close >= 0 && start+close >= end
}

func isDocumentPlaceholderKey(key string) bool {
	if key == "" || strings.TrimSpace(key) != key {
		return false
	}
	for _, character := range key {
		if character <= ' ' || character == '{' || character == '}' || character == '<' || character == '>' {
			return false
		}
	}
	return true
}

func isIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if character != '_' && (character < 'a' || character > 'z') && (character < '0' || character > '9') {
			return false
		}
	}
	return true
}

func isAllowedDocumentField(templateType, key string) bool {
	if fields, ok := documentTemplateFields[templateType]; ok {
		if _, allowed := fields[key]; allowed {
			return true
		}
	}
	if templateType == templateTypeAppendixA && strings.HasPrefix(key, "sample.measurements.") {
		return isIdentifier(strings.TrimPrefix(key, "sample.measurements."))
	}
	return false
}

func isAllowedDocumentSection(templateType, section string) bool {
	return section == "samples" || (templateType == templateTypeProtocol && section == "findings")
}

func validateDocumentRepeatRows(document string, tokens []docxTemplateToken) error {
	var sections []docxTemplateToken
	for _, token := range tokens {
		if token.isSection {
			sections = append(sections, token)
		}
	}
	if len(sections) == 0 {
		return nil
	}
	rows := findDocxTableRows(document)
	consumed := 0
	for _, row := range rows {
		var rowMarkers []docxTemplateToken
		for _, section := range sections {
			if section.start >= row.start && section.end <= row.end {
				rowMarkers = append(rowMarkers, section)
			}
		}
		if len(rowMarkers) == 0 {
			continue
		}
		if len(rowMarkers) != 2 || !rowMarkers[0].open || rowMarkers[1].open || rowMarkers[0].section != rowMarkers[1].section {
			return fmt.Errorf("each repeated-row section must have one matching open/close pair in the same table row")
		}
		consumed += len(rowMarkers)
	}
	if consumed != len(sections) {
		return fmt.Errorf("repeated-row markers must be contained in one table row")
	}
	return nil
}

func findDocxTableRows(document string) []docxTableRowSpan {
	var rows []docxTableRowSpan
	for position := 0; position < len(document); {
		row, ok := findDocxTableRow(document, position)
		if !ok {
			break
		}
		rows = append(rows, row)
		position = row.end
	}
	return rows
}

func findDocxTableRow(document string, position int) (docxTableRowSpan, bool) {
	for position < len(document) {
		start := strings.Index(document[position:], "<w:tr")
		if start < 0 {
			return docxTableRowSpan{}, false
		}
		start += position
		nameEnd := start + len("<w:tr")
		if nameEnd < len(document) && document[nameEnd] != '>' && document[nameEnd] != ' ' && document[nameEnd] != '\t' && document[nameEnd] != '\n' && document[nameEnd] != '\r' {
			position = nameEnd
			continue
		}
		end := strings.Index(document[nameEnd:], "</w:tr>")
		if end < 0 {
			return docxTableRowSpan{}, false
		}
		end += nameEnd + len("</w:tr>")
		return docxTableRowSpan{start: start, end: end}, true
	}
	return docxTableRowSpan{}, false
}

func renderDocxWithRows(content []byte, values map[string]string, repeatedRows docxTemplateRows) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	for _, file := range archive.File {
		header := file.FileHeader
		header.CRC32 = 0
		header.CompressedSize64 = 0
		header.UncompressedSize64 = 0
		part, err := writer.CreateHeader(&header)
		if err != nil {
			return nil, err
		}
		stream, err := file.Open()
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(stream)
		closeErr := stream.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if strings.HasPrefix(file.Name, "word/") && strings.HasSuffix(strings.ToLower(file.Name), ".xml") {
			if file.Name == "word/document.xml" {
				data, err = renderDocxTableRows(data, values, repeatedRows)
				if err != nil {
					return nil, err
				}
			} else {
				data = replaceDocxPlaceholders(data, values)
			}
		}
		if _, err := part.Write(data); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func renderDocxTableRows(data []byte, values map[string]string, repeatedRows docxTemplateRows) ([]byte, error) {
	document := string(data)
	var output strings.Builder
	output.Grow(len(document))
	position := 0
	for position < len(document) {
		row, ok := findDocxTableRow(document, position)
		if !ok {
			output.Write(replaceDocxPlaceholdersWithContext([]byte(document[position:]), values, nil))
			break
		}
		output.Write(replaceDocxPlaceholdersWithContext([]byte(document[position:row.start]), values, nil))
		rowText := document[row.start:row.end]
		tokens, err := scanDocxTemplateTokens(rowText)
		if err != nil {
			return nil, err
		}
		markers := make([]docxTemplateToken, 0, 2)
		for _, token := range tokens {
			if token.isSection {
				markers = append(markers, token)
			}
		}
		if len(markers) == 0 {
			output.Write(replaceDocxPlaceholdersWithContext([]byte(rowText), values, nil))
		} else {
			if len(markers) != 2 || !markers[0].open || markers[1].open || markers[0].section != markers[1].section {
				return nil, fmt.Errorf("each repeated-row section must have one matching open/close pair in the same table row")
			}
			body := rowText[:markers[0].start] + rowText[markers[0].end:markers[1].start] + rowText[markers[1].end:]
			for _, rowValues := range repeatedRows[markers[0].section] {
				output.Write(replaceDocxPlaceholdersWithContext([]byte(body), values, rowValues))
			}
		}
		position = row.end
	}
	return []byte(output.String()), nil
}
