using DocumentFormat.OpenXml;
using DocumentFormat.OpenXml.Packaging;
using DocumentFormat.OpenXml.Wordprocessing;
using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Infrastructure.Documents;

public class OpenXmlDocxGenerator(IAppDbContext db) : IDocxGenerator
{
    public async Task<ProtocolDraftDto> BuildProtocolDraftAsync(
        Guid researchCardId,
        string documentNumber,
        CancellationToken ct = default)
    {
        var card = await db.ResearchCards
            .Include(c => c.WaterBody)
            .Include(c => c.SamplingDates)
            .Include(c => c.Methods).ThenInclude(m => m.Method)
            .Include(c => c.Executors).ThenInclude(e => e.User!).ThenInclude(u => u.Department!).ThenInclude(d => d.Organization)
            .Include(c => c.FishSamples).ThenInclude(s => s.FishSpecies)
            .Include(c => c.FishSamples).ThenInclude(s => s.ParasitologyFindings).ThenInclude(p => p.Parasite)
            .FirstOrDefaultAsync(c => c.Id == researchCardId, ct)
            ?? throw new InvalidOperationException("Карточка исследования не найдена.");

        var dept = card.Executors.FirstOrDefault(e => e.RoleInResearch == ResearchCardRole.Author)?.User?.Department
                   ?? card.Executors.FirstOrDefault()?.User?.Department;

        var draft = new ProtocolDraftDto
        {
            ResearchCardId = card.Id,
            DocumentNumber = documentNumber,
            DocumentDate = DateOnly.FromDateTime(DateTime.Now),
            OrganizationName = dept?.Organization?.Name ?? "Тюменский филиал ФГБНУ «ВНИРО» («Госрыбцентр»)",
            DepartmentName = dept?.Name ?? "ЛАБОРАТОРИЯ ДИАГНОСТИКИ И МОЛЕКУЛЯРНО-ГЕНЕТИЧЕСКОГО АНАЛИЗА",
            SamplingPlace = $"{card.WaterBody?.Name} ({card.WaterBody?.District})",
            SamplingDatesText = card.SamplingDates.Count > 0
                ? string.Join(", ", card.SamplingDates.OrderBy(d => d.SamplingDate).Select(d => d.SamplingDate.ToString("dd.MM.yyyy")))
                : card.CatchPeriodText ?? $"{card.CatchDateStart:dd.MM.yyyy}",
            MethodsText = card.Methods.Count > 0
                ? string.Join(", ", card.Methods.Select(m => m.Method?.Name))
                : "паразитологический, клинический",
            ExaminedCount = card.FishSamples.Sum(s => s.ExaminedCount),
            ClinicalSummary = card.ClinicalSummary ?? string.Empty,
            Conclusion = card.Conclusion ?? string.Empty
        };

        foreach (var sample in card.FishSamples)
        {
            if (sample.ParasitologyFindings.Count == 0)
            {
                draft.Rows.Add(new ProtocolTableRowDto
                {
                    FishSpecies = sample.FishSpecies?.CommonName ?? "-",
                    FishAge = sample.FishAge ?? "-",
                    ParasiteName = "Не обнаружено"
                });
            }
            else
            {
                foreach (var f in sample.ParasitologyFindings)
                {
                    draft.Rows.Add(new ProtocolTableRowDto
                    {
                        FishSpecies = sample.FishSpecies?.CommonName ?? "-",
                        FishAge = sample.FishAge ?? "-",
                        ParasiteName = f.Parasite?.Name ?? "-",
                        Extensity = f.ExtensityPercent?.ToString("0.##") ?? (f.InfectedCount.HasValue ? $"{f.InfectedCount} из {sample.ExaminedCount}" : "-"),
                        Intensity = f.IntensityMean?.ToString("0.##") ?? "-",
                        Amplitude = f.AmplitudeMin.HasValue && f.AmplitudeMax.HasValue ? $"{f.AmplitudeMin}-{f.AmplitudeMax}" : "-"
                    });
                }
            }
        }

        return draft;
    }

    public async Task<GeneratedDocument> GenerateProtocolFromDraftAsync(
        ProtocolDraftDto draft,
        Guid userId,
        CancellationToken ct = default)
    {
        var template = await db.DocumentTemplates
            .Where(t => t.TemplateType == TemplateType.Protocol && t.IsActive)
            .OrderByDescending(t => t.VersionNumber)
            .FirstOrDefaultAsync(ct);

        if (template is null)
        {
            template = new DocumentTemplate
            {
                TemplateType = TemplateType.Protocol,
                VersionNumber = 1,
                FileName = "default_protocol_v1.docx",
                IsActive = true
            };
            db.DocumentTemplates.Add(template);
        }

        var bytes = BuildProtocolDocx(draft);
        var doc = new GeneratedDocument
        {
            ResearchCardId = draft.ResearchCardId == Guid.Empty ? null : draft.ResearchCardId,
            TemplateId = template.Id,
            DocumentNumber = draft.DocumentNumber,
            DocumentDate = draft.DocumentDate,
            DocumentBinary = bytes
        };

        db.GeneratedDocuments.Add(doc);
        await db.SaveChangesAsync(ct);
        return doc;
    }

    public async Task<GeneratedDocument> GenerateProtocolAsync(
        Guid researchCardId,
        Guid userId,
        string documentNumber,
        CancellationToken ct = default)
    {
        var draft = await BuildProtocolDraftAsync(researchCardId, documentNumber, ct);
        return await GenerateProtocolFromDraftAsync(draft, userId, ct);
    }

    public Task<byte[]> GenerateAppendixABytesAsync(
        IEnumerable<ResearchCard> cards,
        string periodTitle,
        CancellationToken ct = default)
    {
        using var ms = new MemoryStream();
        using (var wordDoc = WordprocessingDocument.Create(ms, WordprocessingDocumentType.Document))
        {
            var mainPart = wordDoc.AddMainDocumentPart();
            mainPart.Document = new Document(new Body());
            var body = mainPart.Document.Body!;

            body.Append(CreateParagraph($"ПРИЛОЖЕНИЕ А — Сводка за период: {periodTitle}", bold: true, fontSizeHalfPt: "26"));

            var table = CreateBorderedTable();
            table.Append(CreateRow(true,
                "№", "Организация", "№ зоны", "Район вылова", "Период вылова", "Вид ВБР", "Паразиты и показатели"));

            var idx = 1;
            foreach (var card in cards)
            {
                foreach (var sample in card.FishSamples)
                {
                    var findingsText = sample.ParasitologyFindings.Count == 0
                        ? (sample.ParasitesInMusclesAbsent ? "В мышцах паразиты не обнаружены" : "Нет данных")
                        : string.Join("; ", sample.ParasitologyFindings.Select(f =>
                            $"{f.Parasite?.Name}: ЭИ – {f.ExtensityPercent ?? 0:0.##} %, ИИ – {f.IntensityMean ?? 0:0.##} экз."));

                    table.Append(CreateRow(false,
                        idx++.ToString(),
                        card.Executors.FirstOrDefault()?.User?.Department?.Organization?.ShortName ?? "ВНИРО",
                        card.WaterBody?.ZoneNumber ?? "",
                        $"{card.WaterBody?.Name} ({card.WaterBody?.District})",
                        card.CatchPeriodText ?? $"{card.CatchDateStart:dd.MM.yyyy}",
                        sample.FishSpecies?.CommonName ?? "",
                        $"Исследовано {sample.ExaminedCount} экз. {findingsText}"));
                }
            }

            body.Append(table);
            mainPart.Document.Save();
        }

        return Task.FromResult(ms.ToArray());
    }

    private static byte[] BuildProtocolDocx(ProtocolDraftDto draft)
    {
        using var ms = new MemoryStream();
        using (var wordDoc = WordprocessingDocument.Create(ms, WordprocessingDocumentType.Document))
        {
            var mainPart = wordDoc.AddMainDocumentPart();
            mainPart.Document = new Document(new Body());
            var body = mainPart.Document.Body!;

            body.Append(CreateParagraph(draft.OrganizationName, bold: true, fontSizeHalfPt: "24", center: true));
            body.Append(CreateParagraph(draft.DepartmentName, bold: true, fontSizeHalfPt: "22", center: true));
            body.Append(CreateParagraph($"ПРОТОКОЛ № {draft.DocumentNumber} от {draft.DocumentDate:dd.MM.yyyy} г.", bold: true, fontSizeHalfPt: "24", center: true));
            body.Append(CreateParagraph("ихтиопатологических исследований", bold: true, fontSizeHalfPt: "22", center: true));

            body.Append(CreateParagraph($"Место отбора материала: {draft.SamplingPlace}"));
            body.Append(CreateParagraph($"Дата отбора проб: {draft.SamplingDatesText}"));
            body.Append(CreateParagraph($"Методы исследования: {draft.MethodsText}"));
            body.Append(CreateParagraph($"Количество исследованных рыб: {draft.ExaminedCount} экз."));

            if (!string.IsNullOrWhiteSpace(draft.ClinicalSummary))
                body.Append(CreateParagraph($"Клинический анализ: {draft.ClinicalSummary}"));

            body.Append(CreateParagraph("Таблица 1 – Зараженность рыб", bold: true));

            var table = CreateBorderedTable();
            table.Append(CreateRow(true, "Вид (форма) рыбы", "Возраст", "Вид паразита", "ЭИ (%)", "ИИ, экз.", "АИ, экз."));

            foreach (var row in draft.Rows)
                table.Append(CreateRow(false, row.FishSpecies, row.FishAge, row.ParasiteName, row.Extensity, row.Intensity, row.Amplitude));

            body.Append(table);

            if (!string.IsNullOrWhiteSpace(draft.Conclusion))
                body.Append(CreateParagraph($"Заключение: {draft.Conclusion}"));

            mainPart.Document.Save();
        }

        return ms.ToArray();
    }

    private static Paragraph CreateParagraph(string text, bool bold = false, string fontSizeHalfPt = "22", bool center = false)
    {
        var runProps = new RunProperties(new FontSize { Val = fontSizeHalfPt });
        if (bold) runProps.Append(new Bold());
        var run = new Run(runProps, new Text(text));
        var p = new Paragraph(run);
        if (center)
            p.ParagraphProperties = new ParagraphProperties(new Justification { Val = JustificationValues.Center });
        return p;
    }

    private static Table CreateBorderedTable()
    {
        var tbl = new Table();
        tbl.AppendChild(new TableProperties(
            new TableBorders(
                new TopBorder { Val = BorderValues.Single, Size = 4 },
                new BottomBorder { Val = BorderValues.Single, Size = 4 },
                new LeftBorder { Val = BorderValues.Single, Size = 4 },
                new RightBorder { Val = BorderValues.Single, Size = 4 },
                new InsideHorizontalBorder { Val = BorderValues.Single, Size = 4 },
                new InsideVerticalBorder { Val = BorderValues.Single, Size = 4 })));
        return tbl;
    }

    private static TableRow CreateRow(bool isHeader, params string[] cells)
    {
        var tr = new TableRow();
        foreach (var text in cells)
        {
            var runProps = new RunProperties(new FontSize { Val = "20" });
            if (isHeader) runProps.Append(new Bold());
            tr.Append(new TableCell(new Paragraph(new Run(runProps, new Text(text)))));
        }
        return tr;
    }
}
