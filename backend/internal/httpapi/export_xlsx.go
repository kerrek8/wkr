package httpapi

import (
	"fmt"
	"net/http"
	"time"

	"github.com/xuri/excelize/v2"
)

func (s *server) exportCardsXLSX(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r)
	rows, params, ok := s.exportRows(w, r, user)
	if !ok {
		return
	}
	book := excelize.NewFile()
	defer func() {
		if err := book.Close(); err != nil {
			s.logger.Error("closing XLSX export", "error", err)
		}
	}()
	err := book.SetSheetDimension("Sheet1", fmt.Sprintf("A1:F%d", len(rows)+1))
	var stream *excelize.StreamWriter
	if err == nil {
		stream, err = book.NewStreamWriter("Sheet1")
	}
	if err == nil {
		err = stream.SetRow("A1", []interface{}{"Номер", "Название", "Статус", "Тип", "Водоём", "Изменено"})
	}
	for i := 0; err == nil && i < len(rows); i++ {
		row := &rows[i]
		err = stream.SetRow(fmt.Sprintf("A%d", i+2), []interface{}{row.CardNumber, row.Title, row.Status, row.ResearchType, row.WaterBody, row.UpdatedAt.Time.Format(time.RFC3339)})
	}
	if err == nil {
		err = stream.Flush()
	}
	if err != nil {
		s.logger.Error("building XLSX export", "error", err)
		writeError(w, 500, "export_error", "Не удалось сформировать XLSX")
		return
	}
	buffer, err := book.WriteToBuffer()
	if err != nil {
		s.logger.Error("encoding XLSX export", "error", err)
		writeError(w, 500, "export_error", "Не удалось сформировать XLSX")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", "attachment; filename=research-cards.xlsx")
	if _, err := w.Write(buffer.Bytes()); err != nil {
		return
	}
	s.auditExport(r, user, params, "xlsx")
}
