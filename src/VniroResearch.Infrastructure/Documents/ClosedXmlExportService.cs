using System.Text;
using ClosedXML.Excel;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;

namespace VniroResearch.Infrastructure.Documents;

public class ClosedXmlExportService : IExcelExportService
{
    public Task<byte[]> ExportToXlsxAsync(IEnumerable<ResearchSearchItemDto> items, CancellationToken ct = default)
    {
        using var wb = new XLWorkbook();
        var ws = wb.Worksheets.Add("Исследования ВНИРО");

        string[] headers = ["Название", "Водоём", "Район", "Период вылова", "Виды рыб", "Паразитофауна", "Автор", "Статус"];
        for (var col = 0; col < headers.Length; col++)
        {
            var cell = ws.Cell(1, col + 1);
            cell.Value = headers[col];
            cell.Style.Font.Bold = true;
            cell.Style.Fill.BackgroundColor = XLColor.FromHtml("#0F4C81");
            cell.Style.Font.FontColor = XLColor.White;
        }

        var row = 2;
        foreach (var item in items)
        {
            ct.ThrowIfCancellationRequested();
            ws.Cell(row, 1).Value = item.Title;
            ws.Cell(row, 2).Value = item.WaterBodyName;
            ws.Cell(row, 3).Value = item.District;
            ws.Cell(row, 4).Value = item.CatchPeriod;
            ws.Cell(row, 5).Value = item.FishSpeciesList;
            ws.Cell(row, 6).Value = item.ParasitesSummary;
            ws.Cell(row, 7).Value = item.AuthorName;
            ws.Cell(row, 8).Value = item.Status.ToString();
            row++;
        }

        ws.Columns().AdjustToContents();
        using var ms = new MemoryStream();
        wb.SaveAs(ms);
        return Task.FromResult(ms.ToArray());
    }

    public Task<byte[]> ExportToCsvAsync(IEnumerable<ResearchSearchItemDto> items, CancellationToken ct = default)
    {
        var sb = new StringBuilder();
        sb.AppendLine("Название;Водоём;Район;Период вылова;Виды рыб;Паразитофауна;Автор;Статус");
        foreach (var item in items)
        {
            ct.ThrowIfCancellationRequested();
            sb.AppendLine(string.Join(';',
                Escape(item.Title),
                Escape(item.WaterBodyName),
                Escape(item.District),
                Escape(item.CatchPeriod),
                Escape(item.FishSpeciesList),
                Escape(item.ParasitesSummary),
                Escape(item.AuthorName),
                item.Status.ToString()));
        }

        var preamble = Encoding.UTF8.GetPreamble();
        var body = Encoding.UTF8.GetBytes(sb.ToString());
        var result = new byte[preamble.Length + body.Length];
        preamble.CopyTo(result, 0);
        body.CopyTo(result, preamble.Length);
        return Task.FromResult(result);
    }

    private static string Escape(string s) => $"\"{s.Replace("\"", "\"\"")}\"";
}
