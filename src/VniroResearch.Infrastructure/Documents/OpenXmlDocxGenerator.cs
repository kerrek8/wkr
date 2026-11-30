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

        var authorUser = card.Executors.FirstOrDefault(e => e.RoleInResearch == ResearchCardRole.Author)?.User
                         ?? card.Executors.FirstOrDefault()?.User;
        var dept = authorUser?.Department;
        var orgName = dept?.Organization?.Name ?? "Тюменский филиал ФГБНУ «ВНИРО» («Госрыбцентр»)";
        var orgAddress = !string.IsNullOrWhiteSpace(dept?.Organization?.Address)
            ? $"Адрес: {dept.Organization.Address}"
            : "Адрес: 625023, г. Тюмень, ул. Одесская, 33, оф. 101, 102";

        var samplingDatesText = card.SamplingDates.Count > 0
            ? string.Join(", ", card.SamplingDates.OrderBy(d => d.SamplingDate).Select(d => d.SamplingDate.ToString("dd.MM.yyyy")))
            : card.CatchPeriodText ?? (card.CatchDateStart.HasValue ? $"{card.CatchDateStart:dd.MM.yyyy}" : string.Empty);

        var analysisDatesText = card.AnalysisDateStart.HasValue
            ? (card.AnalysisDateEnd.HasValue && card.AnalysisDateEnd != card.AnalysisDateStart
                ? $"{card.AnalysisDateStart:dd.MM.yyyy} – {card.AnalysisDateEnd:dd.MM.yyyy}"
                : $"{card.AnalysisDateStart:dd.MM.yyyy}")
            : samplingDatesText;

        var materialParts = card.FishSamples
            .GroupBy(s => s.FishSpecies?.CommonName ?? "Рыба")
            .Select(g =>
            {
                var ages = g.Select(x => x.FishAge).Where(a => !string.IsNullOrWhiteSpace(a)).Distinct().ToList();
                return ages.Count > 0 ? $"{g.Key.ToLowerInvariant()} ({string.Join(", ", ages)})" : g.Key.ToLowerInvariant();
            })
            .ToList();
        var examinedTotal = card.FishSamples.Sum(s => s.ExaminedCount);

        var parasitesFound = card.FishSamples
            .SelectMany(s => s.ParasitologyFindings)
            .Select(f => f.Parasite?.Name)
            .Where(n => !string.IsNullOrWhiteSpace(n))
            .Distinct()
            .ToList();
        var parasitologySummary = parasitesFound.Count > 0
            ? $"Зарегистрировано видов паразитов ({parasitesFound.Count}): {string.Join(", ", parasitesFound)} (таблица 1)."
            : "Паразиты не обнаружены.";

        var placeText = string.IsNullOrWhiteSpace(card.WaterBody?.District)
            ? card.WaterBody?.Name ?? string.Empty
            : $"{card.WaterBody!.Name} ({card.WaterBody.District})";

        var literatureFromMethods = card.Methods
            .Select(m => m.Method?.ReferenceDocument)
            .Where(r => !string.IsNullOrWhiteSpace(r))
            .Distinct()
            .ToList();

        var draft = new ProtocolDraftDto
        {
            ResearchCardId = card.Id,
            DocumentNumber = documentNumber,
            DocumentDate = DateOnly.FromDateTime(DateTime.Now),
            OrganizationName = orgName,
            DepartmentName = (dept?.Name ?? "ЛАБОРАТОРИЯ ДИАГНОСТИКИ И МОЛЕКУЛЯРНО-ГЕНЕТИЧЕСКОГО АНАЛИЗА").ToUpperInvariant(),
            OrganizationAddress = orgAddress,
            SamplingPlace = placeText,
            SamplingDatesText = samplingDatesText,
            MethodsText = card.Methods.Count > 0
                ? string.Join(", ", card.Methods.Select(m => m.Method?.Name))
                : "паразитологический, клинический согласно изданию «Паразиты рыб. Руководство по изучению» (Быховская-Павловская, 1985) [1].",
            ResearchMaterialText = materialParts.Count > 0
                ? $"паразитологический анализ – {string.Join(", ", materialParts)}."
                : "паразитологический и клинический анализ.",
            ExaminedCount = examinedTotal,
            ExaminedCountText = $"{examinedTotal} экз.",
            AnalysisDatesText = analysisDatesText,
            ClinicalSummary = card.ClinicalSummary ?? string.Empty,
            ParasitologySummary = parasitologySummary,
            TableCaption = string.IsNullOrWhiteSpace(card.WaterBody?.Name)
                ? "Таблица 1 – Зараженность рыб"
                : $"Таблица 1 – Зараженность рыб ({card.WaterBody.Name})",
            Conclusion = card.Conclusion ?? string.Empty,
            LiteratureText = literatureFromMethods.Count > 0
                ? string.Join("\n", literatureFromMethods)
                : "Быховская-Павловская И.Е. Паразиты рыб: руководство по изучению. Л.: Наука, 1985. 121 с.",
            ExecutorName = authorUser?.FullName ?? string.Empty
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

            // Нижний колонтитул «1 из N»
            var footerPart = mainPart.AddNewPart<FooterPart>();
            footerPart.Footer = CreatePageNumberFooter();
            footerPart.Footer.Save();
            var footerRelId = mainPart.GetIdOfPart(footerPart);

            // 1. Шапка организации (по центру)
            foreach (var line in (draft.InstitutionFullName ?? string.Empty).Split('\n', StringSplitOptions.RemoveEmptyEntries))
                body.Append(CreateParagraph(line.Trim(), bold: false, fontSizeHalfPt: "24", center: true, spacingAfter: "0"));

            body.Append(CreateParagraph(draft.OrganizationName, bold: false, fontSizeHalfPt: "22", center: true, spacingAfter: "0"));
            body.Append(CreateParagraph(draft.DepartmentName, bold: false, fontSizeHalfPt: "22", center: true, spacingAfter: "120"));

            // Полоса с адресом как в эталоне
            if (!string.IsNullOrWhiteSpace(draft.OrganizationAddress))
                body.Append(CreateAddressTable(draft.OrganizationAddress));

            body.Append(CreateParagraph(string.Empty, fontSizeHalfPt: "22", center: true, spacingAfter: "60"));

            // 2. Заголовок ПРОТОКОЛ
            var titleLine = string.IsNullOrWhiteSpace(draft.DocumentNumber)
                ? $"ПРОТОКОЛ от {draft.DocumentDate:dd.MM.yyyy} г."
                : $"ПРОТОКОЛ № {draft.DocumentNumber} от {draft.DocumentDate:dd.MM.yyyy} г.";
            body.Append(CreateParagraph(titleLine, bold: true, fontSizeHalfPt: "24", center: true, spacingAfter: "0"));
            body.Append(CreateParagraph("ихтиопатологических исследований", bold: true, fontSizeHalfPt: "24", center: true, spacingAfter: "180"));

            // 3. Реквизиты исследования (жирная метка + обычный текст, выравнивание по ширине)
            AppendLabeledIfPresent(body, "Место отбора материала: ", draft.SamplingPlace);
            AppendLabeledIfPresent(body, "Дата отбора проб: ", draft.SamplingDatesText);
            AppendLabeledIfPresent(body, "Методы исследования: ", draft.MethodsText);
            AppendLabeledIfPresent(body, "Материал для исследования: ", draft.ResearchMaterialText);

            var countText = !string.IsNullOrWhiteSpace(draft.ExaminedCountText)
                ? draft.ExaminedCountText
                : $"{draft.ExaminedCount} экз.";
            AppendLabeledIfPresent(body, "Количество исследованных рыб: ", countText);
            AppendLabeledIfPresent(body, "Дата анализа: ", draft.AnalysisDatesText);

            // 4. Результаты исследований
            if (!string.IsNullOrWhiteSpace(draft.ClinicalSummary))
            {
                body.Append(CreateMixedParagraph(
                    JustificationValues.Both, "120", "276",
                    ("Результаты исследований. ", true, false, "24"),
                    ("Клинический анализ. ", true, true, "24"),
                    (draft.ClinicalSummary, false, false, "24")));
            }

            if (!string.IsNullOrWhiteSpace(draft.ParasitologySummary))
                AppendLabeledIfPresent(body, "Паразитологический анализ. ", draft.ParasitologySummary);

            body.Append(CreateParagraph(string.Empty, fontSizeHalfPt: "22", spacingAfter: "60"));
            body.Append(CreateParagraph(draft.TableCaption, bold: false, fontSizeHalfPt: "24", spacingAfter: "80"));

            // 5. Таблица 1 с двухуровневой объединённой шапкой как в эталоне
            body.Append(BuildReferenceProtocolTable(draft.Rows));

            body.Append(CreateParagraph(string.Empty, fontSizeHalfPt: "22", spacingAfter: "80"));

            // 6. Заключение и дополнительные правки / примечания
            if (!string.IsNullOrWhiteSpace(draft.Conclusion))
                AppendLabeledIfPresent(body, "Заключение. ", draft.Conclusion);

            if (!string.IsNullOrWhiteSpace(draft.AdditionalNotes))
                AppendLabeledIfPresent(body, "Примечания и правки. ", draft.AdditionalNotes);

            // 7. Литература и оборудование
            if (!string.IsNullOrWhiteSpace(draft.LiteratureText))
            {
                body.Append(CreateParagraph("Литература", bold: true, fontSizeHalfPt: "24", center: true, spacingAfter: "80"));
                foreach (var litLine in draft.LiteratureText.Split('\n', StringSplitOptions.RemoveEmptyEntries))
                    body.Append(CreateJustifiedParagraph(litLine.Trim(), "24", "80"));
            }

            if (!string.IsNullOrWhiteSpace(draft.EquipmentText))
                AppendLabeledIfPresent(body, "Используемое оборудование: ", draft.EquipmentText);

            body.Append(CreateParagraph(string.Empty, fontSizeHalfPt: "22", spacingAfter: "120"));

            // 8. Блок исполнителя
            var execLines = (draft.ExecutorTitle ?? string.Empty).Split('\n', StringSplitOptions.RemoveEmptyEntries);
            for (var i = 0; i < execLines.Length; i++)
            {
                var isLast = i == execLines.Length - 1;
                if (isLast && !string.IsNullOrWhiteSpace(draft.ExecutorName))
                {
                    body.Append(CreateSignOffParagraph(execLines[i].Trim(), draft.ExecutorName));
                }
                else
                {
                    body.Append(CreateParagraph(execLines[i].Trim(), fontSizeHalfPt: "22", spacingAfter: "0"));
                }
            }
            if (execLines.Length == 0 && !string.IsNullOrWhiteSpace(draft.ExecutorName))
                body.Append(CreateParagraph($"Исполнитель: {draft.ExecutorName}", fontSizeHalfPt: "22", spacingAfter: "120"));

            body.Append(CreateParagraph(string.Empty, fontSizeHalfPt: "22", spacingAfter: "180"));

            // 9. Финальные пометки
            if (!string.IsNullOrWhiteSpace(draft.CopiesCountText))
                body.Append(CreateParagraph(draft.CopiesCountText, bold: true, italic: true, fontSizeHalfPt: "20", center: true, spacingAfter: "40"));

            body.Append(CreateParagraph("Окончание протокола", bold: true, italic: true, fontSizeHalfPt: "20", center: true, spacingAfter: "0"));

            // Параметры страницы A4 и поля по ГОСТ
            body.Append(new SectionProperties(
                new FooterReference { Type = HeaderFooterValues.Default, Id = footerRelId },
                new PageSize { Width = 11906U, Height = 16838U },
                new PageMargin
                {
                    Top = 1135,
                    Right = 850U,
                    Bottom = 1134,
                    Left = 1701U,
                    Header = 708U,
                    Footer = 708U,
                    Gutter = 0U
                }));

            mainPart.Document.Save();
        }

        return ms.ToArray();
    }

    private static void AppendLabeledIfPresent(Body body, string label, string? value)
    {
        if (string.IsNullOrWhiteSpace(value)) return;
        body.Append(CreateMixedParagraph(
            JustificationValues.Both, "120", "276",
            (label, true, false, "24"),
            (value.Trim(), false, false, "24")));
    }

    private static Table CreateAddressTable(string addressText)
    {
        var tbl = new Table(
            new TableProperties(
                new TableWidth { Width = "9355", Type = TableWidthUnitValues.Dxa },
                new TableBorders(
                    new TopBorder { Val = BorderValues.None },
                    new LeftBorder { Val = BorderValues.None },
                    new RightBorder { Val = BorderValues.None },
                    new InsideHorizontalBorder { Val = BorderValues.None },
                    new InsideVerticalBorder { Val = BorderValues.None },
                    new BottomBorder { Val = BorderValues.Single, Size = 6 })));

        tbl.Append(new TableRow(
            new TableCell(
                new TableCellProperties(new TableCellWidth { Width = "9355", Type = TableWidthUnitValues.Dxa }),
                CreateParagraph(addressText, fontSizeHalfPt: "20", center: true, spacingAfter: "40"))));
        return tbl;
    }

    private static Table BuildReferenceProtocolTable(List<ProtocolTableRowDto> rows)
    {
        var tbl = CreateBorderedTable();
        tbl.GetFirstChild<TableProperties>()!.Append(new TableWidth { Width = "9355", Type = TableWidthUnitValues.Dxa });

        // Шапка строка 0
        var header0 = new TableRow();
        header0.Append(CreateHeaderCell("Вид (форма) рыбы", vMergeRestart: true));
        header0.Append(CreateHeaderCell("Возраст", vMergeRestart: true));
        header0.Append(CreateHeaderCell("Вид паразита", vMergeRestart: true));
        header0.Append(CreateHeaderCell("Статистические показатели зараженности", gridSpan: 3));
        tbl.Append(header0);

        // Шапка строка 1
        var header1 = new TableRow();
        header1.Append(CreateHeaderCell(string.Empty, vMergeContinue: true));
        header1.Append(CreateHeaderCell(string.Empty, vMergeContinue: true));
        header1.Append(CreateHeaderCell(string.Empty, vMergeContinue: true));
        header1.Append(CreateHeaderCell("ЭИ, экз."));
        header1.Append(CreateHeaderCell("ИИ, экз."));
        header1.Append(CreateHeaderCell("АИ, экз."));
        tbl.Append(header1);

        string? currentGroupDate = null;
        foreach (var row in rows)
        {
            if (!string.IsNullOrWhiteSpace(row.GroupDate) &&
                !string.Equals(currentGroupDate, row.GroupDate.Trim(), StringComparison.OrdinalIgnoreCase))
            {
                currentGroupDate = row.GroupDate.Trim();
                var dateRow = new TableRow();
                var dateCell = new TableCell(
                    new TableCellProperties(new GridSpan { Val = 6 }),
                    CreateParagraph(currentGroupDate, bold: true, fontSizeHalfPt: "20", center: true, spacingAfter: "20"));
                dateRow.Append(dateCell);
                tbl.Append(dateRow);
            }

            tbl.Append(CreateRow(false,
                row.FishSpecies,
                row.FishAge,
                row.ParasiteName,
                row.Extensity,
                row.Intensity,
                row.Amplitude));
        }

        return tbl;
    }

    private static TableCell CreateHeaderCell(string text, bool vMergeRestart = false, bool vMergeContinue = false, int gridSpan = 1)
    {
        var tcPr = new TableCellProperties(new TableCellVerticalAlignment { Val = TableVerticalAlignmentValues.Center });
        if (vMergeRestart) tcPr.Append(new VerticalMerge { Val = MergedCellValues.Restart });
        if (vMergeContinue) tcPr.Append(new VerticalMerge { Val = MergedCellValues.Continue });
        if (gridSpan > 1) tcPr.Append(new GridSpan { Val = gridSpan });

        return new TableCell(tcPr, CreateParagraph(text, bold: true, fontSizeHalfPt: "20", center: true, spacingAfter: "20"));
    }

    private static Footer CreatePageNumberFooter()
    {
        var p = new Paragraph(
            new ParagraphProperties(new Justification { Val = JustificationValues.Center }),
            new Run(new RunProperties(new FontSize { Val = "18" }), new SimpleField { Instruction = "PAGE" }),
            new Run(new RunProperties(new FontSize { Val = "18" }), new Text(" из ") { Space = SpaceProcessingModeValues.Preserve }),
            new Run(new RunProperties(new FontSize { Val = "18" }), new SimpleField { Instruction = "NUMPAGES" }));
        return new Footer(p);
    }

    private static Paragraph CreateSignOffParagraph(string title, string name)
    {
        var pPr = new ParagraphProperties(
            new Tabs(new TabStop { Val = TabStopValues.Right, Position = 9355 }),
            new SpacingBetweenLines { After = "0", Before = "0" });
        return new Paragraph(
            pPr,
            new Run(new RunProperties(new FontSize { Val = "22" }), new Text(title)),
            new Run(new TabChar()),
            new Run(new RunProperties(new FontSize { Val = "22" }), new Text(name)));
    }

    private static Paragraph CreateJustifiedParagraph(string text, string fontSizeHalfPt = "24", string spacingAfter = "120")
    {
        var pPr = new ParagraphProperties(
            new Justification { Val = JustificationValues.Both },
            new SpacingBetweenLines { After = spacingAfter, Line = "276", LineRule = LineSpacingRuleValues.Auto });
        return new Paragraph(pPr, new Run(new RunProperties(new FontSize { Val = fontSizeHalfPt }), new Text(text)));
    }

    private static Paragraph CreateMixedParagraph(
        JustificationValues justification,
        string spacingAfter,
        string lineSpacing,
        params (string Text, bool Bold, bool Italic, string SizeHalfPt)[] segments)
    {
        var pPr = new ParagraphProperties(
            new Justification { Val = justification },
            new SpacingBetweenLines { After = spacingAfter, Line = lineSpacing, LineRule = LineSpacingRuleValues.Auto });

        var p = new Paragraph(pPr);
        foreach (var (text, bold, italic, size) in segments)
        {
            var rPr = new RunProperties(new FontSize { Val = size });
            if (bold) rPr.Append(new Bold());
            if (italic) rPr.Append(new Italic());
            p.Append(new Run(rPr, new Text(text) { Space = SpaceProcessingModeValues.Preserve }));
        }
        return p;
    }

    private static Paragraph CreateParagraph(
        string text,
        bool bold = false,
        string fontSizeHalfPt = "22",
        bool center = false,
        bool italic = false,
        string spacingAfter = "100")
    {
        var runProps = new RunProperties(new FontSize { Val = fontSizeHalfPt });
        if (bold) runProps.Append(new Bold());
        if (italic) runProps.Append(new Italic());
        var run = new Run(runProps, new Text(text) { Space = SpaceProcessingModeValues.Preserve });
        var pPr = new ParagraphProperties(new SpacingBetweenLines { After = spacingAfter });
        if (center)
            pPr.Append(new Justification { Val = JustificationValues.Center });
        return new Paragraph(pPr, run);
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
