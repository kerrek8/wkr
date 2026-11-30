using VniroResearch.Application.Services;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Security;

namespace VniroResearch.Tests.Application;

public class AuthAndAuditTests
{
    [Fact]
    public async Task LoginAndLogout_ShouldSetSessionAndWriteAuditLogs()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        var audit = new AuditService(db);
        var auth = new AuthService(db, new BcryptPasswordHasher(), session, audit);

        var result = await auth.LoginAsync("researcher", "pass123");

        Assert.True(result.IsSuccess);
        Assert.NotNull(session.CurrentUser);
        Assert.Equal("researcher", session.CurrentUser!.Login);
        Assert.True(session.IsInRole(UserRoleCode.Researcher));

        await auth.LogoutAsync();
        Assert.Null(session.CurrentUser);

        var logs = db.AuditLogs.OrderBy(l => l.TimestampUtc).ToList();
        Assert.Equal(2, logs.Count);
        Assert.Equal(AuditActionType.Login, logs[0].ActionType);
        Assert.Equal(AuditActionType.Logout, logs[1].ActionType);
    }

    [Fact]
    public async Task LoginAsync_WithInvalidPassword_ShouldFailAndLogFailedAttempt()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        var auth = new AuthService(db, new BcryptPasswordHasher(), session, new AuditService(db));

        var result = await auth.LoginAsync("researcher", "wrong");

        Assert.False(result.IsSuccess);
        Assert.Null(session.CurrentUser);
        var log = db.AuditLogs.Single();
        Assert.Equal(AuditActionType.Login, log.ActionType);
        Assert.Contains("Неверный пароль", log.NewValueJson);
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
        var auth = new AuthService(db, new BcryptPasswordHasher(), session, new AuditService(db));

        var result = await auth.LoginAsync("researcher", "pass123");

        Assert.False(result.IsSuccess);
    }

    [Fact]
    public async Task AuditService_ShouldPersistUnescapedCyrillic()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var audit = new AuditService(db);
        var entityId = Guid.NewGuid();
        await audit.LogAsync(seed.Researcher.Id, "ResearchCard", entityId, AuditActionType.Create, null, new { Title = "тест" });

        var log = db.AuditLogs.Single();
        Assert.Contains("тест", log.NewValueJson);
        Assert.DoesNotContain("\\u0442", log.NewValueJson);
    }
}
