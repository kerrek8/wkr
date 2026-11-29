using VniroResearch.Application.DTOs;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Tests.Application;

public class ResearchCardWorkflowTests
{
    [Fact]
    public async Task FindPotentialDuplicates_ShouldDetectActiveAndIgnoreSoftDeletedCards()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        session.SetSession(new(seed.Researcher.Id, seed.Researcher.Login, seed.Researcher.FullName, seed.Department.Id, UserRoleCode.Researcher));

        var service = new ResearchCardService(db, session, new AuditService(db));
        var dto = new SaveResearchCardDto
        {
            Title = "Мониторинг плотвы",
            ResearchTypeId = seed.ResearchType.Id,
            DepartmentId = seed.Department.Id,
            WaterBodyId = seed.WaterBody.Id,
            CatchDateStart = new DateOnly(2022, 5, 17),
            CatchDateEnd = new DateOnly(2022, 5, 26)
        };

        var created = await service.SaveDraftAsync(dto);
        Assert.True(created.IsSuccess);

        var dupes = await service.FindPotentialDuplicatesAsync(dto.Title, dto.WaterBodyId, dto.CatchDateStart, dto.CatchDateEnd);
        Assert.Single(dupes);

        await service.DeleteAsync(created.Value!.Id);
        var dupesAfterDelete = await service.FindPotentialDuplicatesAsync(dto.Title, dto.WaterBodyId, dto.CatchDateStart, dto.CatchDateEnd);
        Assert.Empty(dupesAfterDelete);
    }

    [Fact]
    public async Task Workflow_ResearcherCannotApprove_HeadCanApproveOrReturnPreservingSamples()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var fish = new FishSpecies { CommonName = "Тугун" };
        var parasite = new Parasite { Name = "Trichodina sp." };
        db.FishSpecies.Add(fish);
        db.Parasites.Add(parasite);
        await db.SaveChangesAsync();

        var session = new CurrentUserService();
        session.SetSession(new(seed.Researcher.Id, seed.Researcher.Login, seed.Researcher.FullName, seed.Department.Id, UserRoleCode.Researcher));

        var service = new ResearchCardService(db, session, new AuditService(db));
        var saved = await service.SaveDraftAsync(new SaveResearchCardDto
        {
            Title = "Проба тугуна",
            ResearchTypeId = seed.ResearchType.Id,
            DepartmentId = seed.Department.Id,
            WaterBodyId = seed.WaterBody.Id,
            FishSamples =
            [
                new FishSampleDto
                {
                    FishSpeciesId = fish.Id,
                    ExaminedCount = 8,
                    Findings = [new ParasitologyFindingDto { ParasiteId = parasite.Id, InfectedCount = 1, IntensityMean = 3.0m }]
                }
            ]
        });
        Assert.True(saved.IsSuccess);

        var submit = await service.SubmitForReviewAsync(saved.Value!.Id);
        Assert.True(submit.IsSuccess);
        Assert.Equal(ResearchStatus.InReview, submit.Value!.Status);

        // Researcher tries to approve own card -> rejected
        var researcherApprove = await service.ApproveAsync(saved.Value.Id);
        Assert.False(researcherApprove.IsSuccess);

        // Head returns for revision -> Draft + ReviewComment + samples preserved
        session.SetSession(new(seed.Head.Id, seed.Head.Login, seed.Head.FullName, seed.Department.Id, UserRoleCode.HeadOfLab));
        var returned = await service.ReturnForRevisionAsync(saved.Value.Id, "Уточните дату отбора");
        Assert.True(returned.IsSuccess);
        Assert.Equal(ResearchStatus.Draft, returned.Value!.Status);
        Assert.Equal("Уточните дату отбора", returned.Value.ReviewComment);
        Assert.Single(returned.Value.FishSamples);
        Assert.Single(returned.Value.FishSamples.First().ParasitologyFindings);

        // Resubmit and approve
        session.SetSession(new(seed.Researcher.Id, seed.Researcher.Login, seed.Researcher.FullName, seed.Department.Id, UserRoleCode.Researcher));
        await service.SubmitForReviewAsync(saved.Value.Id);

        session.SetSession(new(seed.Head.Id, seed.Head.Login, seed.Head.FullName, seed.Department.Id, UserRoleCode.HeadOfLab));
        var approved = await service.ApproveAsync(saved.Value.Id);
        Assert.True(approved.IsSuccess);
        Assert.Equal(ResearchStatus.Approved, approved.Value!.Status);

        // Researcher cannot edit approved card
        session.SetSession(new(seed.Researcher.Id, seed.Researcher.Login, seed.Researcher.FullName, seed.Department.Id, UserRoleCode.Researcher));
        var editApproved = await service.SaveDraftAsync(new SaveResearchCardDto
        {
            Id = saved.Value.Id,
            Title = "Попытка правки",
            ResearchTypeId = seed.ResearchType.Id,
            DepartmentId = seed.Department.Id,
            WaterBodyId = seed.WaterBody.Id
        });
        Assert.False(editApproved.IsSuccess);
    }
}
