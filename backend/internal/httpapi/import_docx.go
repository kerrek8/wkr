package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxImportDocumentXMLBytes int64 = 64 * 1024 * 1024

func importTableRows(content []byte) ([][][]string, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("файл не является корректным DOCX")
	}
	for _, file := range archive.File {
		if file.Name != "word/document.xml" {
			continue
		}
		stream, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("не удалось открыть document.xml")
		}
		defer func() {
			if closeErr := stream.Close(); closeErr != nil {
				slog.Error("failed to close document.xml", "error", closeErr)
			}
		}()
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
								if _, scanErr := fmt.Sscanf(attr.Value, "%d", &cellSpan); scanErr != nil || cellSpan < 1 {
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
							if cellMerge == "continue" {
								previous, ok := activeMerges[gridColumn]
								if !ok {
									return nil, fmt.Errorf("неполное объединение vMerge")
								}
								text = previous
								nextMerges[gridColumn] = previous
							} else if cellMerge == "restart" {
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
