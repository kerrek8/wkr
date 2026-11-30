using VniroResearch.Application.Services;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Persistence;
using VniroResearch.Infrastructure.Security;

namespace VniroResearch.Tests.Infrastructure;

public class SeedDataTests
{
    [Fact]
    public async Task EnsureSeededAsync_ShouldBeIdempotent_AndAllowLoginForSeededUsers()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var hasher = new BcryptPasswordHasher();

        await SeedData.EnsureSeededAsync(db, hasher);
        await SeedData.EnsureSeededAsync(db, hasher);

        Assert.Equal(3, db.Roles.Count());
        Assert.Equal(3, db.Users.Count());
        Assert.Equal(10, db.IndicatorDefinitions.Count());

        var session = new CurrentUserService();
        var auth = new AuthService(db, hasher, session, new AuditService(db));
        var loginRes = await auth.LoginAsync("researcher", "researcher123");

        Assert.True(loginRes.IsSuccess);
        Assert.Equal(UserRoleCode.Researcher, loginRes.Value!.Role);
    }
}
