using System.IO;
using DocumentFormat.OpenXml.Packaging;
using DocumentFormat.OpenXml.Wordprocessing;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Documents;

namespace VniroResearch.Tests.Infrastructure;

public class OpenXmlDocxGeneratorTests
{
    [Fact]
    public async Task GenerateProtocolAsync_ShouldProduceValidDocxWithCardDataAndPinTemplateVersion()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var fish = new FishSpecies { CommonName = "Тугун" };
        var parasite = new Parasite { Name = "Trichodina sp." };
        var method = new ResearchMethod { Name = "паразитологический", ReferenceDocument = "Быховская-Павловская, 1985" };
        db.FishSpecies.Add(fish);
        db.Parasites.Add(parasite);
        db.ResearchMethods.Add(method);

        var tmplV1 = new DocumentTemplate
        {
            TemplateType = TemplateType.Protocol,
            VersionNumber = 1,
            FileName = "protocol_v1.docx",
            IsActive = true
        };
        db.DocumentTemplates.Add(tmplV1);

        var card = new ResearchCard
        {
            Title = "Протокол УНП Волково",
            ResearchTypeId = seed.ResearchType.Id,
            WaterBodyId = seed.WaterBody.Id,
            CatchDateStart = new DateOnly(2022, 5, 17),
            CatchDateEnd = new DateOnly(2022, 5, 26),
            ClinicalSummary = "Признаки инфекционного заболевания",
            Conclusion = "Уровень заражения – носительство."
        };
        card.Executors.Add(new ResearchExecutor { ResearchCardId = card.Id, UserId = seed.Researcher.Id, RoleInResearch = ResearchCardRole.Author });
        card.SamplingDates.Add(new ResearchSamplingDate { ResearchCardId = card.Id, SamplingDate = new DateOnly(2022, 5, 17) });
        card.Methods.Add(new ResearchCardMethod { ResearchCardId = card.Id, MethodId = method.Id });
        var sample = new FishSample
        {
            ResearchCardId = card.Id,
            FishSpeciesId = fish.Id,
            FishAge = "00",
            ExaminedCount = 8
        };
        sample.ParasitologyFindings.Add(new ParasitologyFinding
        {
            FishSampleId = sample.Id,
            ParasiteId = parasite.Id,
            InfectedCount = 1,
            IntensityMean = 3.0m
        });
        card.FishSamples.Add(sample);
        db.ResearchCards.Add(card);
        await db.SaveChangesAsync();

        var generator = new OpenXmlDocxGenerator(db);
        var generated = await generator.GenerateProtocolAsync(card.Id, seed.Researcher.Id, "П-2022/01");

        Assert.Equal(tmplV1.Id, generated.TemplateId);
        Assert.NotEmpty(generated.DocumentBinary);

        // Verify valid docx structure and text content
        using var ms = new MemoryStream(generated.DocumentBinary);
        using var doc = WordprocessingDocument.Open(ms, false);
        var text = doc.MainDocumentPart!.Document!.Body!.InnerText;
        Assert.Contains("р. Иртыш", text);
        Assert.Contains("Тугун", text);
        Assert.Contains("Trichodina sp.", text);

        // Deactivate v1, activate v2 -> historical GeneratedDocument still points to v1
        tmplV1.IsActive = false;
        var tmplV2 = new DocumentTemplate { TemplateType = TemplateType.Protocol, VersionNumber = 2, FileName = "protocol_v2.docx", IsActive = true };
        db.DocumentTemplates.Add(tmplV2);
        await db.SaveChangesAsync();

        var stored = db.GeneratedDocuments.Single(d => d.Id == generated.Id);
        Assert.Equal(tmplV1.Id, stored.TemplateId);
    }

    [Fact]
    public async Task BuildAndGenerateProtocolFromDraft_ShouldApplyManualEdits()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        db.DocumentTemplates.Add(new DocumentTemplate
        {
            TemplateType = TemplateType.Protocol,
            VersionNumber = 1,
            FileName = "protocol_v1.docx",
            IsActive = true
        });

        var card = new ResearchCard
        {
            Title = "Редактируемый протокол",
            ResearchTypeId = seed.ResearchType.Id,
            WaterBodyId = seed.WaterBody.Id,
            ClinicalSummary = "Исходная клиника",
            Conclusion = "Исходное заключение"
        };
        db.ResearchCards.Add(card);
        await db.SaveChangesAsync();

        var generator = new OpenXmlDocxGenerator(db);
        var draft = await generator.BuildProtocolDraftAsync(card.Id, "П-2026/99");
        draft.Conclusion = "Отредактированное вручную заключение";
        draft.AdditionalNotes = "Дополнительная пометка редактора: требуется повторный отбор.";
        draft.ExecutorName = "И. Н. Тараданов";
        draft.Rows.Add(new()
        {
            GroupDate = "17 мая",
            FishSpecies = "Карась",
            FishAge = "2+",
            ParasiteName = "Diplostomum sp.",
            Extensity = "25",
            Intensity = "4.5",
            Amplitude = "2-7"
        });

        var generated = await generator.GenerateProtocolFromDraftAsync(draft, seed.Researcher.Id);

        using var ms = new MemoryStream(generated.DocumentBinary);
        using var doc = WordprocessingDocument.Open(ms, false);
        var text = doc.MainDocumentPart!.Document!.Body!.InnerText;
        Assert.Contains("П-2026/99", text);
        Assert.Contains("Статистические показатели зараженности", text);
        Assert.Contains("17 мая", text);
        Assert.Contains("Отредактированное вручную заключение", text);
        Assert.Contains("Дополнительная пометка редактора: требуется повторный отбор.", text);
        Assert.Contains("Diplostomum sp.", text);
        Assert.Contains("И. Н. Тараданов", text);
        Assert.Contains("Окончание протокола", text);
        Assert.NotEmpty(doc.MainDocumentPart.FooterParts);
    }
}
