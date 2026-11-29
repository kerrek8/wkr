using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Common;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.Services;

public class CurrentUserService : ICurrentUserService
{
    public UserSession? CurrentUser { get; private set; }

    public void SetSession(UserSession? session) => CurrentUser = session;

    public bool IsInRole(UserRoleCode role) => CurrentUser?.Role == role;
}

public class AuthService(IAppDbContext db, IPasswordHasher passwordHasher, ICurrentUserService currentUserService)
{
    public async Task<Result<UserSession>> LoginAsync(string login, string password, CancellationToken ct = default)
    {
        if (string.IsNullOrWhiteSpace(login) || string.IsNullOrWhiteSpace(password))
            return Result<UserSession>.Failure("Введите логин и пароль.");

        var normalizedLogin = login.Trim();
        var user = await db.Users
            .Include(u => u.Role)
            .FirstOrDefaultAsync(u => u.Login == normalizedLogin, ct);

        if (user is null || !user.IsActive || user.Role is null)
            return Result<UserSession>.Failure("Неверный логин или учётная запись отключена.");

        if (!passwordHasher.Verify(password, user.PasswordHash))
            return Result<UserSession>.Failure("Неверный пароль.");

        var session = new UserSession(user.Id, user.Login, user.FullName, user.DepartmentId, user.Role.Code);
        currentUserService.SetSession(session);
        return Result<UserSession>.Success(session);
    }

    public void Logout() => currentUserService.SetSession(null);
}
