package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	maxDocumentTemplateXMLBytes         = 16 << 20
	maxGeneratedDocumentBytes     int64 = maxFileSize
	maxRenderedDocumentPartBytes  int64 = 32 << 20
	maxRenderedDocumentInputBytes int64 = 64 << 20
)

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
		sample.finding.intensity sample.finding.abundance sample.finding.amplitude sample.finding.id sample.finding.code sample.finding.localization_id
		sample.finding.localization sample.finding.infected_count sample.finding.extensity_percent sample.finding.intensity_mean
		sample.finding.amplitude_min sample.finding.amplitude_max sample.finding.abundance_index sample.finding.average_number
		finding.id finding.code finding.parasite finding.localization_id finding.localization finding.infected_count
		finding.extensity_percent finding.intensity_mean finding.amplitude_min finding.amplitude_max finding.amplitude
		finding.abundance_index finding.average_number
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
	for sampleIndex := range projection.Samples {
		sample := &projection.Samples[sampleIndex]
		sampleValues := sample.templateValues(sampleIndex + 1)
		rows["samples"] = append(rows["samples"], sampleValues)
		for findingIndex := range sample.Findings {
			findingValues := sample.templateValues(sampleIndex + 1)
			setFindingTemplateValues(findingValues, sample.Findings[findingIndex], sample.ExaminedCount)
			rows["findings"] = append(rows["findings"], findingValues)
		}
	}
	return rows
}

func (sample *documentSampleProjection) templateValues(rowNumber int) map[string]string {
	values := make(map[string]string, 20+len(sample.Measurements))
	for field := range documentTemplateFields[templateTypeProtocol] {
		if strings.HasPrefix(field, "sample.") || strings.HasPrefix(field, "finding.") {
			values[field] = "—"
		}
	}
	fields := map[string]string{
		"id": strconv.Itoa(int(sample.ID)), "fish_species": sample.FishSpecies, "fish_species_code": sample.FishCode,
		"fish_age": sample.FishAge, "age": sample.FishAge, "examined_count": sample.ExaminedCount, "sample_weight_or_size": sample.Weight,
		"note": sample.Note, "sanitary_status": sample.Sanitary, "date": sample.Date,
		"catch_area": sample.CatchArea, "catch_period": sample.CatchPeriod, "zone": sample.Zone,
	}
	for key, value := range fields {
		if value != "" {
			setDocumentValue(values, "sample", key, value)
		}
	}
	setDocumentValue(values, "row", "number", strconv.Itoa(rowNumber))

	parasites := make([]string, 0, len(sample.Findings))
	for findingIndex := range sample.Findings {
		if sample.Findings[findingIndex].Name != "" {
			parasites = append(parasites, sample.Findings[findingIndex].Name)
		}
	}
	if len(parasites) > 0 {
		setDocumentValue(values, "sample", "parasitology", strings.Join(parasites, ", "))
	}
	if len(sample.Findings) > 0 {
		setFindingTemplateValues(values, sample.Findings[0], sample.ExaminedCount)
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

func setFindingTemplateValues(values map[string]string, finding documentFindingProjection, examinedCount string) {
	fields := map[string]string{
		"id": strconv.Itoa(int(finding.ID)), "code": finding.Code, "parasite": finding.Name,
		"localization_id": finding.LocalizationID, "localization": finding.Localization,
		"infected_count": finding.InfectedCount, "extensity_percent": finding.ExtensityPercent,
		"intensity_mean": finding.IntensityMean, "amplitude_min": finding.AmplitudeMin,
		"amplitude_max": finding.AmplitudeMax, "amplitude": findingAmplitude(finding),
		"abundance_index": finding.AbundanceIndex, "average_number": finding.AverageNumber,
	}
	for key, value := range fields {
		if value != "" {
			setDocumentValue(values, "finding", key, value)
			setDocumentValue(values, "sample.finding", key, value)
		}
	}
	setDocumentValue(values, "sample.finding", "prevalence", findingPrevalence(finding, examinedCount))
	if finding.IntensityMean != "" {
		setDocumentValue(values, "sample.finding", "intensity", finding.IntensityMean)
	}
	if finding.AbundanceIndex != "" {
		setDocumentValue(values, "sample.finding", "abundance", finding.AbundanceIndex)
	}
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
	for fileIndex := range archive.File {
		file := archive.File[fileIndex]
		if !strings.HasPrefix(file.Name, "word/") || !strings.HasSuffix(strings.ToLower(file.Name), ".xml") {
			continue
		}
		if file.Name == "word/document.xml" {
			if foundDocument {
				return fmt.Errorf("DOCX contains duplicate main documents")
			}
			foundDocument = true
		}
		if file.UncompressedSize64 > uint64(maxDocumentTemplateXMLBytes) ||
			file.UncompressedSize64 > uint64(2*maxDocumentTemplateXMLBytes)-uint64(totalXMLBytes) {
			return fmt.Errorf("DOCX template XML exceeds the validation limit")
		}
		stream, openErr := file.Open()
		if openErr != nil {
			return fmt.Errorf("open DOCX part %q: %w", file.Name, openErr)
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, maxDocumentTemplateXMLBytes+1))
		partCloseErr := stream.Close()
		if readErr != nil {
			return fmt.Errorf("read DOCX part %q: %w", file.Name, readErr)
		}
		if partCloseErr != nil {
			return fmt.Errorf("close DOCX part %q: %w", file.Name, partCloseErr)
		}
		if len(data) > maxDocumentTemplateXMLBytes {
			return fmt.Errorf("DOCX template XML exceeds the validation limit")
		}
		totalXMLBytes += int64(len(data))
		if xmlErr := validateXML(data); xmlErr != nil {
			return fmt.Errorf("invalid XML in DOCX part %q: %w", file.Name, xmlErr)
		}
		tokens, tokenErr := scanDocxTemplateTokensInXML(string(data))
		if tokenErr != nil {
			return fmt.Errorf("invalid placeholder in DOCX part %q: %w", file.Name, tokenErr)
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
			if repeatErr := validateDocumentRepeatRows(string(data), tokens); repeatErr != nil {
				return repeatErr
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

func documentTemplateContract(content []byte) (fields, sections map[string]struct{}, err error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid DOCX archive: %w", err)
	}
	fields = make(map[string]struct{})
	sections = make(map[string]struct{})
	var totalXMLBytes int64
	foundDocument := false
	for fileIndex := range archive.File {
		file := archive.File[fileIndex]
		if !strings.HasPrefix(file.Name, "word/") || !strings.HasSuffix(strings.ToLower(file.Name), ".xml") {
			continue
		}
		if file.Name == "word/document.xml" {
			foundDocument = true
		}
		if file.UncompressedSize64 > uint64(maxDocumentTemplateXMLBytes) ||
			file.UncompressedSize64 > uint64(2*maxDocumentTemplateXMLBytes)-uint64(totalXMLBytes) {
			return nil, nil, fmt.Errorf("DOCX template XML exceeds the validation limit")
		}
		stream, openErr := file.Open()
		if openErr != nil {
			return nil, nil, fmt.Errorf("open DOCX part %q: %w", file.Name, openErr)
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, maxDocumentTemplateXMLBytes+1))
		partCloseErr := stream.Close()
		if readErr != nil {
			return nil, nil, fmt.Errorf("read DOCX part %q: %w", file.Name, readErr)
		}
		if partCloseErr != nil {
			return nil, nil, fmt.Errorf("close DOCX part %q: %w", file.Name, partCloseErr)
		}
		if len(data) > maxDocumentTemplateXMLBytes {
			return nil, nil, fmt.Errorf("DOCX template XML exceeds the validation limit")
		}
		totalXMLBytes += int64(len(data))
		tokens, tokenErr := scanDocxTemplateTokensInXML(string(data))
		if tokenErr != nil {
			return nil, nil, fmt.Errorf("invalid placeholder in DOCX part %q: %w", file.Name, tokenErr)
		}
		for _, token := range tokens {
			if token.isSection {
				sections[token.section] = struct{}{}
			} else {
				fields[token.key] = struct{}{}
			}
		}
	}
	if !foundDocument {
		return nil, nil, fmt.Errorf("DOCX is missing word/document.xml")
	}
	return fields, sections, nil
}

func validateXML(data []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	depth, roots := 0, 0
	for {
		token, err := decoder.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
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

func scanDocxTemplateTokensInXML(document string) ([]docxTemplateToken, error) {
	var tokens []docxTemplateToken
	position := 0
	for _, paragraph := range findDocxParagraphs(document) {
		before, err := scanDocxTokenGroup(document, position, paragraph.start, false)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, before...)
		inside, err := scanDocxTokenGroup(document, paragraph.start, paragraph.end, true)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, inside...)
		position = paragraph.end
	}
	after, err := scanDocxTokenGroup(document, position, len(document), false)
	if err != nil {
		return nil, err
	}
	tokens = append(tokens, after...)

	scanPosition := 0
	for scanPosition < len(document) {
		opener := ""
		switch {
		case strings.HasPrefix(document[scanPosition:], "{{"):
			opener = "{{"
		case strings.HasPrefix(document[scanPosition:], "${"):
			opener = "${"
		case strings.HasPrefix(document[scanPosition:], "<<"):
			opener = "<<"
		}
		if opener != "" {
			if !isInsideWordText(document, scanPosition, scanPosition+len(opener)) {
				return nil, fmt.Errorf("token at byte %d must be in a w:t text node", scanPosition)
			}
			scanPosition += len(opener)
			continue
		}
		scanPosition++
	}
	return tokens, nil
}

type docxParagraphSpan struct {
	start int
	end   int
}

type docxTextNodeSpan struct {
	contentStart int
	contentEnd   int
	end          int
	logicalStart int
	logicalEnd   int
}

func findDocxParagraphs(document string) []docxParagraphSpan {
	var paragraphs []docxParagraphSpan
	for position := 0; position < len(document); {
		start := strings.Index(document[position:], "<w:p")
		if start < 0 {
			break
		}
		start += position
		nameEnd := start + len("<w:p")
		if nameEnd < len(document) && document[nameEnd] != '>' && document[nameEnd] != ' ' && document[nameEnd] != '\t' && document[nameEnd] != '\n' && document[nameEnd] != '\r' {
			position = nameEnd
			continue
		}
		end := strings.Index(document[nameEnd:], "</w:p>")
		if end < 0 {
			break
		}
		end += nameEnd + len("</w:p>")
		paragraphs = append(paragraphs, docxParagraphSpan{start: start, end: end})
		position = end
	}
	return paragraphs
}

func findDocxTextNodes(document string, start, end int) ([]docxTextNodeSpan, error) {
	var nodes []docxTextNodeSpan
	for position := start; position < end; {
		textStart := strings.Index(document[position:end], "<w:t")
		if textStart < 0 {
			break
		}
		textStart += position
		nameEnd := textStart + len("<w:t")
		if nameEnd < end && document[nameEnd] != '>' && document[nameEnd] != ' ' && document[nameEnd] != '\t' && document[nameEnd] != '\n' && document[nameEnd] != '\r' {
			position = nameEnd
			continue
		}
		openEnd := strings.IndexByte(document[textStart:end], '>')
		if openEnd < 0 {
			return nil, fmt.Errorf("malformed w:t element")
		}
		contentStart := textStart + openEnd + 1
		if contentStart > textStart && document[contentStart-2:contentStart] == "/>" {
			position = contentStart
			continue
		}
		closeOffset := strings.Index(document[contentStart:end], "</w:t>")
		if closeOffset < 0 {
			return nil, fmt.Errorf("unclosed w:t element")
		}
		contentEnd := contentStart + closeOffset
		nodeEnd := contentEnd + len("</w:t>")
		nodes = append(nodes, docxTextNodeSpan{contentStart: contentStart, contentEnd: contentEnd, end: nodeEnd})
		position = nodeEnd
	}
	return nodes, nil
}

func scanDocxTokenGroup(document string, start, end int, joinRuns bool) ([]docxTemplateToken, error) {
	nodes, err := findDocxTextNodes(document, start, end)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, nil
	}
	var tokens []docxTemplateToken
	for first := 0; first < len(nodes); {
		last := first + 1
		if joinRuns {
			last = len(nodes)
		}
		var combined strings.Builder
		for i := first; i < last; i++ {
			nodes[i].logicalStart = combined.Len()
			combined.WriteString(document[nodes[i].contentStart:nodes[i].contentEnd])
			nodes[i].logicalEnd = combined.Len()
		}
		groupTokens, err := scanDocxTemplateText(combined.String())
		if err != nil {
			return nil, err
		}
		for _, token := range groupTokens {
			startNode, endNode := -1, -1
			for i := first; i < last; i++ {
				if token.start >= nodes[i].logicalStart && token.start < nodes[i].logicalEnd {
					startNode = i
				}
				if token.end > nodes[i].logicalStart && token.end <= nodes[i].logicalEnd {
					endNode = i
				}
			}
			if startNode < 0 || endNode < 0 {
				return nil, fmt.Errorf("placeholder does not map to a w:t text node")
			}
			token.start = nodes[startNode].contentStart + token.start - nodes[startNode].logicalStart
			token.end = nodes[endNode].contentStart + token.end - nodes[endNode].logicalStart
			tokens = append(tokens, token)
		}
		first = last
	}
	return tokens, nil
}

func scanDocxTemplateText(text string) ([]docxTemplateToken, error) {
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
	closeOffset := strings.Index(text[start:], "</w:t>")
	return closeOffset >= 0 && start+closeOffset >= end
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
	return renderDocxWithLimits(content, values, repeatedRows, maxGeneratedDocumentBytes, maxRenderedDocumentPartBytes, maxRenderedDocumentInputBytes)
}

func renderDocxWithLimits(content []byte, values map[string]string, repeatedRows docxTemplateRows, archiveLimit, partLimit, expandedLimit int64) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, err
	}
	output := &boundedBuffer{limit: archiveLimit}
	writer := zip.NewWriter(output)
	var expandedBytes int64
	for fileIndex := range archive.File {
		file := archive.File[fileIndex]
		remaining := expandedLimit - expandedBytes
		if remaining < 0 || file.UncompressedSize64 > uint64(remaining) {
			return nil, errDocumentTooLarge
		}
		stream, openErr := file.Open()
		if openErr != nil {
			return nil, openErr
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, remaining+1))
		partCloseErr := stream.Close()
		if readErr != nil {
			return nil, readErr
		}
		if partCloseErr != nil {
			return nil, partCloseErr
		}
		if int64(len(data)) > remaining {
			return nil, errDocumentTooLarge
		}
		expandedBytes += int64(len(data))

		if strings.HasPrefix(file.Name, "word/") && strings.HasSuffix(strings.ToLower(file.Name), ".xml") {
			var rendered []byte
			var renderErr error
			if file.Name == "word/document.xml" {
				rendered, renderErr = renderDocxTableRowsWithLimit(data, values, repeatedRows, partLimit)
			} else {
				rendered, renderErr = replaceDocxPlaceholdersXML(data, values, nil, partLimit)
			}
			if renderErr != nil {
				return nil, renderErr
			}
			data = rendered

		}

		header := file.FileHeader
		header.CRC32 = 0
		header.CompressedSize64 = 0
		header.UncompressedSize64 = 0
		part, createErr := writer.CreateHeader(&header)
		if createErr != nil {
			return nil, createErr
		}
		if _, writeErr := part.Write(data); writeErr != nil {
			return nil, writeErr
		}
	}
	if zipCloseErr := writer.Close(); zipCloseErr != nil {
		return nil, zipCloseErr
	}
	return output.Bytes(), nil
}

var errDocumentTooLarge = errors.New("generated DOCX exceeds the configured size limit")

type boundedBuffer struct {
	buffer bytes.Buffer
	limit  int64
}

func (buffer *boundedBuffer) Write(data []byte) (int, error) {
	if int64(len(data)) > buffer.limit-int64(buffer.buffer.Len()) {
		return 0, errDocumentTooLarge
	}
	return buffer.buffer.Write(data)
}

func (buffer *boundedBuffer) WriteString(data string) error {
	if int64(len(data)) > buffer.limit-int64(buffer.buffer.Len()) {
		return errDocumentTooLarge
	}
	_, err := buffer.buffer.WriteString(data)
	return err
}

func (buffer *boundedBuffer) Bytes() []byte {
	return buffer.buffer.Bytes()
}

func renderDocxTableRowsWithLimit(data []byte, values map[string]string, repeatedRows docxTemplateRows, limit int64) ([]byte, error) {
	document := string(data)
	output := &boundedBuffer{limit: limit}
	position := 0
	dateHeader := ""
	for position < len(document) {
		row, ok := findDocxTableRow(document, position)
		if !ok {
			if dateHeader != "" {
				if err := writeDocxXMLFragment(dateHeader, values, nil, output); err != nil {
					return nil, err
				}
			}
			if err := writeDocxXMLFragment(document[position:], values, nil, output); err != nil {
				return nil, err
			}
			break
		}
		if err := writeDocxXMLFragment(document[position:row.start], values, nil, output); err != nil {
			return nil, err
		}
		rowText := document[row.start:row.end]
		tokens, err := scanDocxTemplateTokensInXML(rowText)
		if err != nil {
			return nil, err
		}
		markers := make([]docxTemplateToken, 0, 2)
		ordinary := make([]docxTemplateToken, 0, 1)
		for _, token := range tokens {
			if token.isSection {
				markers = append(markers, token)
			} else {
				ordinary = append(ordinary, token)
			}
		}
		switch {
		case len(markers) == 0 && len(ordinary) == 1 && ordinary[0].key == "sample.date":
			dateHeader = rowText
		case len(markers) == 0:
			if dateHeader != "" {
				if err := writeDocxXMLFragment(dateHeader, values, nil, output); err != nil {
					return nil, err
				}
				dateHeader = ""
			}
			if err := writeDocxXMLFragment(rowText, values, nil, output); err != nil {
				return nil, err
			}
		default:
			if len(markers) != 2 || !markers[0].open || markers[1].open || markers[0].section != markers[1].section {
				return nil, fmt.Errorf("each repeated-row section must have one matching open/close pair in the same table row")
			}
			if markers[0].section == "findings" && dateHeader != "" {
				lastDate := ""
				for _, rowValues := range repeatedRows["findings"] {
					date := rowValues["sample.date"]
					if date != lastDate {
						if err := writeDocxXMLFragment(dateHeader, values, map[string]string{"sample.date": date}, output); err != nil {
							return nil, err
						}
						lastDate = date
					}
					if err := writeDocxXMLFragmentWithSections(rowText, values, rowValues, output, true); err != nil {
						return nil, err
					}
				}
				dateHeader = ""
			} else {
				if dateHeader != "" {
					if err := writeDocxXMLFragment(dateHeader, values, nil, output); err != nil {
						return nil, err
					}
					dateHeader = ""
				}
				for _, rowValues := range repeatedRows[markers[0].section] {
					if err := writeDocxXMLFragmentWithSections(rowText, values, rowValues, output, true); err != nil {
						return nil, err
					}
				}
			}
		}
		position = row.end
	}
	return output.Bytes(), nil
}

func replaceDocxPlaceholdersXML(data []byte, values, contextValues map[string]string, limit int64) ([]byte, error) {
	var output boundedBuffer
	output.limit = limit
	if err := writeDocxXMLFragment(string(data), values, contextValues, &output); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func writeDocxXMLFragment(document string, values, contextValues map[string]string, output *boundedBuffer) error {
	return writeDocxXMLFragmentWithSections(document, values, contextValues, output, false)
}

func writeDocxXMLFragmentWithSections(document string, values, contextValues map[string]string, output *boundedBuffer, stripSections bool) error {
	position := 0
	for _, paragraph := range findDocxParagraphs(document) {
		if err := writeDocxTextNodes(document, position, paragraph.start, false, values, contextValues, output, stripSections); err != nil {
			return err
		}
		if err := writeDocxTextNodes(document, paragraph.start, paragraph.end, true, values, contextValues, output, stripSections); err != nil {
			return err
		}
		position = paragraph.end
	}
	return writeDocxTextNodes(document, position, len(document), false, values, contextValues, output, stripSections)
}

func writeDocxTextNodes(document string, start, end int, joinRuns bool, values, contextValues map[string]string, output *boundedBuffer, stripSections bool) error {
	nodes, err := findDocxTextNodes(document, start, end)
	if err != nil {
		return err
	}
	if len(nodes) == 0 {
		return output.WriteString(document[start:end])
	}
	position := start
	for first := 0; first < len(nodes); {
		last := first + 1
		if joinRuns {
			last = len(nodes)
		}
		var combined strings.Builder
		for i := first; i < last; i++ {
			nodes[i].logicalStart = combined.Len()
			combined.WriteString(document[nodes[i].contentStart:nodes[i].contentEnd])
			nodes[i].logicalEnd = combined.Len()
		}
		text := combined.String()
		tokens, scanErr := scanDocxTemplateText(text)
		if scanErr != nil {
			return scanErr
		}
		for i := first; i < last; i++ {
			if writeErr := output.WriteString(document[position:nodes[i].contentStart]); writeErr != nil {
				return writeErr
			}
			if err := writeDocxTextNodeContent(output, text, nodes[i], tokens, values, contextValues, stripSections); err != nil {
				return err
			}
			position = nodes[i].contentEnd
		}
		first = last
	}
	return output.WriteString(document[position:end])
}

func writeDocxTextNodeContent(output *boundedBuffer, text string, node docxTextNodeSpan, tokens []docxTemplateToken, values, contextValues map[string]string, stripSections bool) error {
	position := node.logicalStart
	for _, token := range tokens {
		start := max(token.start, node.logicalStart)
		end := min(token.end, node.logicalEnd)
		if start >= end {
			continue
		}
		value, found := "", token.isSection && stripSections
		if !token.isSection {
			value, found = contextValues[token.key]
			if !found {
				value, found = values[token.key]
			}
		}
		if !found {
			continue
		}
		if start > position {
			if writeErr := output.WriteString(text[position:start]); writeErr != nil {
				return writeErr
			}
		}
		if token.start >= node.logicalStart && token.start < node.logicalEnd {
			if err := xml.EscapeText(output, []byte(value)); err != nil {
				return err
			}
		}
		position = end
	}
	if position < node.logicalEnd {
		return output.WriteString(text[position:node.logicalEnd])
	}
	return nil
}
