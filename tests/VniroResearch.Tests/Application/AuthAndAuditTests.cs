using VniroResearch.Application.Services;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Security;

namespace VniroResearch.Tests.Application;

public class AuthAndAuditTests
{
    [Fact]
    public async Task LoginAsync_WithValidCredentials_ShouldSetSession()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        var auth = new AuthService(db, new BcryptPasswordHasher(), session);

        var result = await auth.LoginAsync("researcher", "pass123");

        Assert.True(result.IsSuccess);
        Assert.NotNull(session.CurrentUser);
        Assert.Equal("researcher", session.CurrentUser!.Login);
        Assert.True(session.IsInRole(UserRoleCode.Researcher));
        Assert.False(session.IsInRole(UserRoleCode.HeadOfLab));
    }

    [Fact]
    public async Task LoginAsync_WithInvalidPassword_ShouldFail()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        var auth = new AuthService(db, new BcryptPasswordHasher(), session);

        var result = await auth.LoginAsync("researcher", "wrong");

        Assert.False(result.IsSuccess);
        Assert.Null(session.CurrentUser);
    }

    [Fact]
    public async Task LoginAsync_WhenUserInactive_ShouldFail()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);
        seed.Researcher.IsActive = false;
        await db.SaveChangesAsync();

        var session = new CurrentUserService();
        var auth = new AuthService(db, new BcryptPasswordHasher(), session);

        var result = await auth.LoginAsync("researcher", "pass123");

        Assert.False(result.IsSuccess);
    }

    [Fact]
    public async Task AuditService_ShouldPersistAuditEntry()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var audit = new AuditService(db);
        var entityId = Guid.NewGuid();
        await audit.LogAsync(seed.Researcher.Id, "ResearchCard", entityId, AuditActionType.Create, null, new { Title = "Test" });

        var log = db.AuditLogs.Single();
        Assert.Equal("ResearchCard", log.EntityName);
        Assert.Equal(entityId, log.EntityId);
        Assert.Equal(AuditActionType.Create, log.ActionType);
        Assert.Contains("Test", log.NewValueJson);
    }
}
