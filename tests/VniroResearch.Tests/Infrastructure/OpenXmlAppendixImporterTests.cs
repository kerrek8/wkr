using System.IO;
using DocumentFormat.OpenXml;
using DocumentFormat.OpenXml.Packaging;
using DocumentFormat.OpenXml.Wordprocessing;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Documents;

namespace VniroResearch.Tests.Infrastructure;

public class OpenXmlAppendixImporterTests
{
    [Fact]
    public async Task ParseFilesAsync_ShouldHandleToZhe_LessThan_NoData_Uncertainty_AndParasites()
    {
        var tempFile = Path.Combine(Path.GetTempPath(), $"vniro_test_{Guid.NewGuid():N}.docx");
        try
        {
            CreateSyntheticAppendixADocx(tempFile);

            await using var db = TestDbHelper.CreateSqliteDb(out var conn);
            await using var _ = conn;
            var seed = await TestDbHelper.SeedMinimalContextAsync(db);

            var importer = new OpenXmlAppendixImporter(db, new AuditService(db));
            var preview = await importer.ParseFilesAsync([tempFile]);

            Assert.Equal(2, preview.Rows.Count);

            var row1 = preview.Rows[0];
            Assert.Equal("Тюменский филиал ФГБНУ «ВНИРО»", row1.OrganizationName);
            Assert.Equal("13118", row1.ZoneNumber);
            Assert.Equal("ряпушка", row1.FishSpeciesName);
            Assert.Equal(ValueQualifier.Exact, row1.Indicators["Pb"].Qualifier);
            Assert.Equal(0.066m, row1.Indicators["Pb"].NumericValue);
            Assert.Equal(0.026m, row1.Indicators["Pb"].UncertaintyValue);
            Assert.Equal(ValueQualifier.NoData, row1.Indicators["NDMA_NDEM"].Qualifier);
            Assert.Equal(ValueQualifier.LessThan, row1.Indicators["DDT"].Qualifier);
            Assert.Equal(0.007m, row1.Indicators["DDT"].NumericValue);
            Assert.Equal(7, row1.ExaminedCount);
            Assert.True(row1.Parasites.Count >= 2);
            Assert.Contains(row1.Parasites, p => p.ParasiteName.Contains("T. crassus") && p.ExtensityPercent == 43.0m);

            // Row 2 has "то же" -> inherits organization from Row 1
            var row2 = preview.Rows[1];
            Assert.Equal("Тюменский филиал ФГБНУ «ВНИРО»", row2.OrganizationName);
            Assert.Equal("карась", row2.FishSpeciesName);

            var commit = await importer.CommitImportAsync(preview, seed.Researcher.Id, seed.ResearchType.Id);
            Assert.Equal(2, commit.ImportedCardsCount);
            Assert.Equal(2, db.ResearchCards.Count());
            Assert.Single(db.AuditLogs, l => l.ActionType == AuditActionType.Import);
        }
        finally
        {
            if (File.Exists(tempFile)) File.Delete(tempFile);
        }
    }

    private static void CreateSyntheticAppendixADocx(string path)
    {
        using var doc = WordprocessingDocument.Create(path, WordprocessingDocumentType.Document);
        var mainPart = doc.AddMainDocumentPart();
        mainPart.Document = new Document(new Body());
        var table = new Table();

        string[] header1 = ["№ п/п", "Наименование организации", "№ зоны", "№ подзоны", "Район вылова", "Период вылова", "Вид водных биологических ресурсов", "Pb", "Cd", "Hg", "As", "Нитрозамины", "ГХЦГ", "ДДТ", "ПХБ", "Цезий 137", "Стронций 90", "Паразиты"];
        string[] row1 = ["15", "Тюменский филиал ФГБНУ «ВНИРО»", "13118", "", "река Мессо-Яха, Тазовский район, ЯНАО", "10.2022", "ряпушка", "0,066+ 0,026", "0,037+ 0,014", "0,242+ 0,068", "0,032+ 0,015", "Нет данных", "0,002+ 0,0003", "Менее 0,007", "Нет данных", "Нет данных", "Нет данных", "Исследовано 7 экз. Паразиты, обнаруженные в других органах: I. erraticus: ЭИ – 100 %, ИИ – 249,0 экз., АИ – 48-395 экз., ИО – 249 экз., СЧ – 3704 экз.; T. crassus: ЭИ – 43,0 %, ИИ – 3,0 экз., АИ – 1-3 экз., ИО – 0,35 экз., СЧ – 13 экз.. Статус – реализовать после промораживания"];
        string[] row2 = ["16", "-«-", "12396", "", "озеро Большой Магат, Нижнетавдинский район", "10.2022", "карась", "0,084+ 0,033", "0,096+ 0,037", "0,089+ 0,025", "0,017+ 0,008", "Нет данных", "Менее 0,002", "Менее 0,007", "Нет данных", "Нет данных", "Нет данных", "Исследовано 7 экз., в мышцах паразиты не обнаружены. Статус – реализация без ограничений"];

        foreach (var cells in new[] { header1, row1, row2 })
        {
            var tr = new TableRow();
            foreach (var c in cells)
                tr.Append(new TableCell(new Paragraph(new Run(new Text(c)))));
            table.Append(tr);
        }

        mainPart.Document.Body!.Append(table);
        mainPart.Document.Save();
    }
}
