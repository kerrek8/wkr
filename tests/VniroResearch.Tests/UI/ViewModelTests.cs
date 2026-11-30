using VniroResearch.Application.Interfaces;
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
        Assert.True(vm.IsCardSaved);
        Assert.True(vm.CanSubmitForReview);
        Assert.False(vm.CanApproveOrReturn);
        Assert.Contains("Черновик сохранён", vm.FeedbackMessage);
    }

    [Fact]
    public async Task ResearchCardViewModel_HeadOfLab_ShouldApproveInReviewCard()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        session.SetSession(new(seed.Researcher.Id, seed.Researcher.Login, seed.Researcher.FullName, seed.Department.Id, UserRoleCode.Researcher));

        var audit = new AuditService(db);
        var card = new ResearchCard
        {
            Title = "Карточка для согласования",
            ResearchTypeId = seed.ResearchType.Id,
            WaterBodyId = seed.WaterBody.Id,
            CatchPeriodText = "05.2022",
            Status = ResearchStatus.Draft
        };
        card.Executors.Add(new ResearchExecutor { ResearchCardId = card.Id, UserId = seed.Researcher.Id, RoleInResearch = ResearchCardRole.Author });
        db.ResearchCards.Add(card);
        await db.SaveChangesAsync();

        var cardService = new ResearchCardService(db, session, audit);
        await cardService.SubmitForReviewAsync(card.Id);

        session.SetSession(new(seed.Head.Id, seed.Head.Login, seed.Head.FullName, seed.Department.Id, UserRoleCode.HeadOfLab));
        var selectedContext = new SelectedCardContext { SelectedCardId = card.Id };

        var vm = new ResearchCardViewModel(
            cardService,
            new DictionaryService(db),
            new AttachmentService(db, session, audit),
            new OpenXmlDocxGenerator(db),
            session,
            selectedContext);

        await vm.LoadDictionariesCommand.ExecuteAsync(null);
        Assert.True(vm.IsCardSaved);
        Assert.True(vm.CanApproveOrReturn);

        vm.ReviewCommentInput = "Замечаний нет";
        await vm.ApproveCommand.ExecuteAsync(null);

        Assert.Equal(ResearchStatus.Approved, vm.CurrentStatus);
        Assert.False(vm.CanApproveOrReturn);
        Assert.Contains("утверждена", vm.FeedbackMessage);
    }

    [Fact]
    public async Task SearchViewModel_ResetFilters_ShouldClearFiltersAndReload()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var card = new ResearchCard
        {
            Title = "Карточка 2022",
            ResearchTypeId = seed.ResearchType.Id,
            WaterBodyId = seed.WaterBody.Id,
            CatchPeriodText = "05.2022"
        };
        db.ResearchCards.Add(card);
        await db.SaveChangesAsync();

        var vm = new SearchViewModel(
            new SearchAndAnalyticsService(db),
            new DictionaryService(db),
            new ClosedXmlExportService());

        await vm.LoadFiltersCommand.ExecuteAsync(null);
        vm.QueryText = "несуществующий";
        await vm.SearchCommand.ExecuteAsync(null);
        Assert.Empty(vm.Results);

        await vm.ResetFiltersCommand.ExecuteAsync(null);
        Assert.Null(vm.QueryText);
        Assert.Single(vm.Results);
    }
}
