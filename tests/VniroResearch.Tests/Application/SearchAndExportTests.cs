using VniroResearch.Application.DTOs;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Documents;

namespace VniroResearch.Tests.Application;

public class SearchAndExportTests
{
    [Fact]
    public async Task SearchAndExport_ShouldFilterByCatchDateFishWaterBody_AndProduceXlsxAndCsv()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var roach = new FishSpecies { CommonName = "Плотва" };
        var pike = new FishSpecies { CommonName = "Щука" };
        db.FishSpecies.AddRange(roach, pike);

        var cardRoach = new ResearchCard
        {
            Title = "Исследование плотвы в мае",
            ResearchTypeId = seed.ResearchType.Id,
            WaterBodyId = seed.WaterBody.Id,
            Status = ResearchStatus.Approved,
            CatchPeriodText = "05.2021",
            CatchDateStart = new DateOnly(2021, 5, 10),
            CatchDateEnd = new DateOnly(2021, 5, 20),
            Conclusion = "Обнаружены паразиты у плотвы"
        };
        cardRoach.Executors.Add(new ResearchExecutor { ResearchCardId = cardRoach.Id, UserId = seed.Researcher.Id, RoleInResearch = ResearchCardRole.Author });
        cardRoach.FishSamples.Add(new FishSample { ResearchCardId = cardRoach.Id, FishSpeciesId = roach.Id, ExaminedCount = 15 });

        var cardPike = new ResearchCard
        {
            Title = "Исследование щуки в июне",
            ResearchTypeId = seed.ResearchType.Id,
            WaterBodyId = seed.WaterBody.Id,
            Status = ResearchStatus.Draft,
            CatchPeriodText = "06.2022",
            CatchDateStart = new DateOnly(2022, 6, 5),
            CatchDateEnd = new DateOnly(2022, 6, 10)
        };
        cardPike.Executors.Add(new ResearchExecutor { ResearchCardId = cardPike.Id, UserId = seed.Researcher.Id, RoleInResearch = ResearchCardRole.Author });
        cardPike.FishSamples.Add(new FishSample { ResearchCardId = cardPike.Id, FishSpeciesId = pike.Id, ExaminedCount = 5 });

        db.ResearchCards.AddRange(cardRoach, cardPike);
        await db.SaveChangesAsync();

        var searchService = new SearchAndAnalyticsService(db);
        var roachResults = await searchService.SearchAsync(new SearchFilterDto
        {
            FishSpeciesId = roach.Id,
            CatchYear = 2021,
            WaterBodyId = seed.WaterBody.Id
        });

        Assert.Single(roachResults);
        Assert.Equal("Исследование плотвы в мае", roachResults[0].Title);

        var stats = await searchService.GetSummaryStatsAsync(new SearchFilterDto());
        Assert.Equal(2, stats.TotalCards);
        Assert.Single(stats.ByStatus, s => s.Label == nameof(ResearchStatus.Approved) && s.Count == 1);

        var exporter = new ClosedXmlExportService();
        var xlsx = await exporter.ExportToXlsxAsync(roachResults);
        var csv = await exporter.ExportToCsvAsync(roachResults);

        Assert.NotEmpty(xlsx);
        Assert.True(xlsx[0] == 0x50 && xlsx[1] == 0x4B); // ZIP/XLSX magic bytes PK
        var csvText = System.Text.Encoding.UTF8.GetString(csv);
        Assert.Contains("Исследование плотвы в мае", csvText);
    }
}
