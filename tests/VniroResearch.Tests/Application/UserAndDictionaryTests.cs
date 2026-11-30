using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Security;

namespace VniroResearch.Tests.Application;

public class UserAndDictionaryTests
{
    [Fact]
    public async Task UserManagement_CreateAndDelete_ShouldGuardSelfDeleteAndLogAudit()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        session.SetSession(new(seed.Admin.Id, seed.Admin.Login, seed.Admin.FullName, seed.Department.Id, UserRoleCode.Admin));
        var audit = new AuditService(db);
        var svc = new UserManagementService(db, new BcryptPasswordHasher(), session, audit);

        var researcherRole = db.Roles.First(r => r.Code == UserRoleCode.Researcher);
        var created = await svc.CreateUserAsync("Новый С.А.", "Лаборант", "newuser", "secret1", seed.Department.Id, researcherRole.Id);
        Assert.True(created.IsSuccess);

        // Duplicate login rejected
        var dup = await svc.CreateUserAsync("Дубль", "Лаборант", "newuser", "secret2", seed.Department.Id, researcherRole.Id);
        Assert.False(dup.IsSuccess);

        // Self-delete rejected
        var selfDel = await svc.DeleteUserAsync(seed.Admin.Id);
        Assert.False(selfDel.IsSuccess);

        // Delete created user succeeds
        var del = await svc.DeleteUserAsync(created.Value!.Id);
        Assert.True(del.IsSuccess);
        Assert.DoesNotContain(db.Users, u => u.Id == created.Value.Id);
        Assert.True(db.AuditLogs.Count(l => l.ActionType == AuditActionType.UserManage) >= 2);
    }

    [Fact]
    public async Task DictionaryService_UpdateAndDelete_ShouldPersistAndLog()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        session.SetSession(new(seed.Admin.Id, seed.Admin.Login, seed.Admin.FullName, seed.Department.Id, UserRoleCode.Admin));
        var dict = new DictionaryService(db, session, new AuditService(db));

        var fish = new FishSpecies { CommonName = "Сиг", EcologicalGroup = "Нехищная" };
        await dict.AddFishSpeciesAsync(fish);

        fish.CommonName = "Сиг-пыжьян";
        await dict.UpdateFishSpeciesAsync(fish);
        Assert.Equal("Сиг-пыжьян", db.FishSpecies.Single(f => f.Id == fish.Id).CommonName);

        await dict.DeleteFishSpeciesAsync(fish);
        Assert.Empty(await dict.GetFishSpeciesAsync(activeOnly: false));
        Assert.Equal(3, db.AuditLogs.Count(l => l.ActionType == AuditActionType.DictionaryManage));
    }
}
