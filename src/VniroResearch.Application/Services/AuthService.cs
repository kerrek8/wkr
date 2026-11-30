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

public class AuthService(
    IAppDbContext db,
    IPasswordHasher passwordHasher,
    ICurrentUserService currentUserService,
    AuditService audit)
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
        {
            await audit.LogAsync(user?.Id, nameof(Domain.Entities.User), user?.Id ?? Guid.Empty, AuditActionType.Login, null,
                new { Login = normalizedLogin, Success = false, Reason = "Пользователь не найден или отключён" }, ct);
            return Result<UserSession>.Failure("Неверный логин или учётная запись отключена.");
        }

        if (!passwordHasher.Verify(password, user.PasswordHash))
        {
            await audit.LogAsync(user.Id, nameof(Domain.Entities.User), user.Id, AuditActionType.Login, null,
                new { Login = normalizedLogin, Success = false, Reason = "Неверный пароль" }, ct);
            return Result<UserSession>.Failure("Неверный пароль.");
        }

        var session = new UserSession(user.Id, user.Login, user.FullName, user.DepartmentId, user.Role.Code);
        currentUserService.SetSession(session);
        await audit.LogAsync(user.Id, nameof(Domain.Entities.User), user.Id, AuditActionType.Login, null,
            new { Login = normalizedLogin, Success = true, Role = user.Role.Code.ToString() }, ct);
        return Result<UserSession>.Success(session);
    }

    public async Task LogoutAsync(CancellationToken ct = default)
    {
        var session = currentUserService.CurrentUser;
        currentUserService.SetSession(null);
        if (session is not null)
        {
            await audit.LogAsync(session.UserId, nameof(Domain.Entities.User), session.UserId, AuditActionType.Logout, null,
                new { session.Login }, ct);
        }
    }
}
