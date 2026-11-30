using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Documents;
using VniroResearch.UI.ViewModels;

namespace VniroResearch.Tests.UI;

public class ViewModelTests
{
    [Fact]
    public async Task SearchViewModel_ShouldLoadAndFilterResults()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var card = new ResearchCard
        {
            Title = "Карточка для SearchVM",
            ResearchTypeId = seed.ResearchType.Id,
            WaterBodyId = seed.WaterBody.Id,
            CatchPeriodText = "05.2022"
        };
        card.Executors.Add(new ResearchExecutor { ResearchCardId = card.Id, UserId = seed.Researcher.Id, RoleInResearch = ResearchCardRole.Author });
        db.ResearchCards.Add(card);
        await db.SaveChangesAsync();

        var vm = new SearchViewModel(
            new SearchAndAnalyticsService(db),
            new DictionaryService(db),
            new ClosedXmlExportService());

        await vm.LoadFiltersCommand.ExecuteAsync(null);
        Assert.Single(vm.Results);
        Assert.Equal("Карточка для SearchVM", vm.Results[0].Title);
    }

    [Fact]
    public async Task ResearchCardViewModel_SaveDraft_ShouldPopulateCardIdAndFeedback()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);
        db.FishSpecies.Add(new FishSpecies { CommonName = "Окунь" });
        await db.SaveChangesAsync();

        var session = new CurrentUserService();
        session.SetSession(new(seed.Researcher.Id, seed.Researcher.Login, seed.Researcher.FullName, seed.Department.Id, UserRoleCode.Researcher));

        var vm = new ResearchCardViewModel(
            new ResearchCardService(db, session, new AuditService(db)),
            new DictionaryService(db),
            new AttachmentService(db, session, new AuditService(db)),
            new OpenXmlDocxGenerator(db),
            session);

        await vm.LoadDictionariesCommand.ExecuteAsync(null);
        vm.Title = "Исследование через VM";
        await vm.SaveDraftCommand.ExecuteAsync(null);

        Assert.NotNull(vm.CardId);
        Assert.Contains("Черновик сохранён", vm.FeedbackMessage);
    }
}
