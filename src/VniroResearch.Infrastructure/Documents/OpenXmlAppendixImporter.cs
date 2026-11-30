using System.Globalization;
using System.Text.RegularExpressions;
using DocumentFormat.OpenXml.Packaging;
using DocumentFormat.OpenXml.Wordprocessing;
using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Infrastructure.Documents;

public partial class OpenXmlAppendixImporter(IAppDbContext db, AuditService audit) : IDocxBatchImporter
{
    private static readonly string[] IndicatorCodes =
        ["Pb", "Cd", "Hg", "As", "NDMA_NDEM", "HCH", "DDT", "PCB", "Cs137", "Sr90"];

    [GeneratedRegex(@"Исследовано\s+(\d+)\s*экз", RegexOptions.IgnoreCase)]
    private static partial Regex ExaminedRegex();

    [GeneratedRegex(@"Статус\s*[–—-]\s*([^\.\n]+)", RegexOptions.IgnoreCase)]
    private static partial Regex StatusRegex();

    [GeneratedRegex(@"([A-ZА-ЯЁ][A-Za-zА-Яа-яЁё\.\s\(\)-]{1,40}?)\s*:\s*ЭИ\s*[–—-]\s*([\d,\.]+)\s*%[^;]*?(?:ИИ\s*[–—-]\s*([\d,\.]+))?", RegexOptions.IgnoreCase)]
    private static partial Regex ParasiteRegex();

    public Task<ImportBatchPreview> ParseFilesAsync(IEnumerable<string> filePaths, CancellationToken ct = default)
    {
        var preview = new ImportBatchPreview();

        foreach (var path in filePaths)
        {
            ct.ThrowIfCancellationRequested();
            if (!File.Exists(path))
            {
                preview.Warnings.Add($"Файл не найден: {path}");
                continue;
            }

            preview.SourceFiles.Add(path);
            ParseSingleDocx(path, preview);
        }

        return Task.FromResult(preview);
    }

    public async Task<ImportCommitResult> CommitImportAsync(
        ImportBatchPreview preview,
        Guid userId,
        Guid defaultResearchTypeId,
        CancellationToken ct = default)
    {
        var result = new ImportCommitResult();

        var defaultBasin = await db.WaterBasins.FirstOrDefaultAsync(ct)
            ?? CreateAndAdd(db.WaterBasins, new WaterBasin { Name = "Обь-Иртышский бассейн" });

        var waterBodies = await db.WaterBodies.ToListAsync(ct);
        var fishList = await db.FishSpecies.ToListAsync(ct);
        var parasiteList = await db.Parasites.ToListAsync(ct);
        var statusList = await db.SanitaryStatuses.ToListAsync(ct);
        var indicators = await EnsureIndicatorDefinitionsAsync(ct);

        foreach (var row in preview.Rows)
        {
            var wb = waterBodies.FirstOrDefault(w => w.Name.Equals(row.WaterBodyName, StringComparison.OrdinalIgnoreCase));
            if (wb is null)
            {
                wb = new WaterBody
                {
                    BasinId = defaultBasin.Id,
                    Name = row.WaterBodyName,
                    District = row.WaterBodyName,
                    ZoneNumber = row.ZoneNumber,
                    SubzoneNumber = row.SubzoneNumber
                };
                db.WaterBodies.Add(wb);
                waterBodies.Add(wb);
            }

            var fish = fishList.FirstOrDefault(f => f.CommonName.Equals(row.FishSpeciesName, StringComparison.OrdinalIgnoreCase));
            if (fish is null)
            {
                fish = new FishSpecies { CommonName = row.FishSpeciesName };
                db.FishSpecies.Add(fish);
                fishList.Add(fish);
            }

            SanitaryStatus? sanitaryStatus = null;
            if (!string.IsNullOrWhiteSpace(row.SanitaryStatusText))
            {
                sanitaryStatus = statusList.FirstOrDefault(s => s.Name.Equals(row.SanitaryStatusText, StringComparison.OrdinalIgnoreCase));
                if (sanitaryStatus is null)
                {
                    sanitaryStatus = new SanitaryStatus { Name = row.SanitaryStatusText };
                    db.SanitaryStatuses.Add(sanitaryStatus);
                    statusList.Add(sanitaryStatus);
                }
            }

            var card = new ResearchCard
            {
                Title = $"Импорт: {row.FishSpeciesName} ({row.WaterBodyName}, {row.CatchPeriodText})",
                ResearchTypeId = defaultResearchTypeId,
                WaterBodyId = wb.Id,
                Status = ResearchStatus.Approved,
                CatchPeriodText = row.CatchPeriodText,
                Conclusion = row.RawParasitesText
            };
            card.Executors.Add(new ResearchExecutor
            {
                ResearchCardId = card.Id,
                UserId = userId,
                RoleInResearch = ResearchCardRole.Author
            });

            var sample = new FishSample
            {
                ResearchCardId = card.Id,
                FishSpeciesId = fish.Id,
                SanitaryStatusId = sanitaryStatus?.Id,
                ExaminedCount = row.ExaminedCount ?? 0,
                ParasitesInMusclesAbsent = row.RawParasitesText.Contains("в мышцах паразиты не обнаружены", StringComparison.OrdinalIgnoreCase)
            };

            foreach (var p in row.Parasites)
            {
                var parasite = parasiteList.FirstOrDefault(x => x.Name.Equals(p.ParasiteName, StringComparison.OrdinalIgnoreCase));
                if (parasite is null)
                {
                    parasite = new Parasite { Name = p.ParasiteName };
                    db.Parasites.Add(parasite);
                    parasiteList.Add(parasite);
                }

                sample.ParasitologyFindings.Add(new ParasitologyFinding
                {
                    FishSampleId = sample.Id,
                    ParasiteId = parasite.Id,
                    ExtensityPercent = p.ExtensityPercent,
                    IntensityMean = p.IntensityMean
                });
            }

            foreach (var kvp in row.Indicators)
            {
                if (!indicators.TryGetValue(kvp.Key, out var def))
                    continue;

                sample.IndicatorMeasurements.Add(new IndicatorMeasurement
                {
                    FishSampleId = sample.Id,
                    IndicatorId = def.Id,
                    ValueQualifier = kvp.Value.Qualifier,
                    NumericValue = kvp.Value.NumericValue,
                    UncertaintyValue = kvp.Value.UncertaintyValue,
                    RawDisplayValue = kvp.Value.RawText
                });
            }

            card.FishSamples.Add(sample);
            db.ResearchCards.Add(card);
            result.ImportedCardsCount++;
        }

        await db.SaveChangesAsync(ct);
        await audit.LogAsync(userId, nameof(ResearchCard), Guid.Empty, AuditActionType.Import, null,
            new { Files = preview.SourceFiles.Select(Path.GetFileName).ToList(), result.ImportedCardsCount }, ct);
        return result;
    }

    private static T CreateAndAdd<T>(DbSet<T> set, T entity) where T : class
    {
        set.Add(entity);
        return entity;
    }

    private async Task<Dictionary<string, IndicatorDefinition>> EnsureIndicatorDefinitionsAsync(CancellationToken ct)
    {
        var existing = await db.IndicatorDefinitions.ToDictionaryAsync(i => i.Code, StringComparer.OrdinalIgnoreCase, ct);
        foreach (var code in IndicatorCodes)
        {
            if (!existing.ContainsKey(code))
            {
                var def = new IndicatorDefinition { Code = code, Name = code, Category = code is "Cs137" or "Sr90" ? "Радиология" : "Химия", Unit = code is "Cs137" or "Sr90" ? "Бк/кг" : "мг/кг" };
                db.IndicatorDefinitions.Add(def);
                existing[code] = def;
            }
        }
        return existing;
    }

    private static void ParseSingleDocx(string path, ImportBatchPreview preview)
    {
        using var doc = WordprocessingDocument.Open(path, false);
        var tables = doc.MainDocumentPart?.Document?.Body?.Elements<Table>() ?? [];
        var lastOrganization = string.Empty;
        var fileName = Path.GetFileName(path);

        foreach (var table in tables)
        {
            foreach (var tr in table.Elements<TableRow>())
            {
                var cells = tr.Elements<TableCell>()
                    .Select(c => string.Join(" ", c.Elements<Paragraph>().Select(p => p.InnerText)).Trim())
                    .ToList();

                if (cells.Count < 18 || !int.TryParse(cells[0], out var rowNumber))
                    continue;

                var org = cells[1];
                if (IsSameAsPreviousMarker(org))
                    org = lastOrganization;
                else
                    lastOrganization = org;

                var row = new ImportedRowDto
                {
                    SourceFile = fileName,
                    RowNumber = rowNumber,
                    OrganizationName = org,
                    ZoneNumber = string.IsNullOrWhiteSpace(cells[2]) ? null : cells[2],
                    SubzoneNumber = string.IsNullOrWhiteSpace(cells[3]) ? null : cells[3],
                    WaterBodyName = cells[4],
                    CatchPeriodText = cells[5],
                    FishSpeciesName = cells[6],
                    RawParasitesText = cells[17]
                };

                for (var i = 0; i < IndicatorCodes.Length; i++)
                    row.Indicators[IndicatorCodes[i]] = ParseIndicatorCell(cells[7 + i]);

                ParseParasitesCell(cells[17], row);
                preview.Rows.Add(row);
            }
        }
    }

    private static ParsedIndicatorValue ParseIndicatorCell(string raw)
    {
        var text = raw.Trim();
        if (string.IsNullOrWhiteSpace(text) || text.Contains("Нет данных", StringComparison.OrdinalIgnoreCase))
            return new ParsedIndicatorValue { Qualifier = ValueQualifier.NoData, RawText = text };

        if (text.StartsWith("Менее", StringComparison.OrdinalIgnoreCase))
        {
            var numStr = text.Replace("Менее", "", StringComparison.OrdinalIgnoreCase).Trim();
            return new ParsedIndicatorValue
            {
                Qualifier = ValueQualifier.LessThan,
                NumericValue = TryParseRussianDecimal(numStr),
                RawText = text
            };
        }

        var parts = text.Split(['+', '±'], StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries);
        return new ParsedIndicatorValue
        {
            Qualifier = ValueQualifier.Exact,
            NumericValue = parts.Length > 0 ? TryParseRussianDecimal(parts[0]) : null,
            UncertaintyValue = parts.Length > 1 ? TryParseRussianDecimal(parts[1]) : null,
            RawText = text
        };
    }

    private static void ParseParasitesCell(string text, ImportedRowDto row)
    {
        var exMatch = ExaminedRegex().Match(text);
        if (exMatch.Success && int.TryParse(exMatch.Groups[1].Value, out var examined))
            row.ExaminedCount = examined;

        var stMatch = StatusRegex().Match(text);
        if (stMatch.Success)
            row.SanitaryStatusText = stMatch.Groups[1].Value.Trim();

        foreach (Match m in ParasiteRegex().Matches(text))
        {
            var name = m.Groups[1].Value.Trim();
            // Strip leading prefix like "Паразиты, обнаруженные в других органах:"
            var colonIdx = name.LastIndexOf(':');
            if (colonIdx >= 0)
                name = name[(colonIdx + 1)..].Trim();

            row.Parasites.Add(new ParsedParasiteDto
            {
                ParasiteName = name,
                ExtensityPercent = TryParseRussianDecimal(m.Groups[2].Value),
                IntensityMean = m.Groups[3].Success ? TryParseRussianDecimal(m.Groups[3].Value) : null
            });
        }
    }

    private static bool IsSameAsPreviousMarker(string value)
    {
        var trimmed = value.Trim();
        return string.IsNullOrWhiteSpace(trimmed)
               || trimmed.Equals("то же", StringComparison.OrdinalIgnoreCase)
               || trimmed is "-«-" or "«-»" or "-\"-" or "\"-\"" or "—«—" or "- « -";
    }

    private static decimal? TryParseRussianDecimal(string s)
    {
        var normalized = s.Trim().Replace(',', '.');
        return decimal.TryParse(normalized, NumberStyles.Any, CultureInfo.InvariantCulture, out var val) ? val : null;
    }
}
