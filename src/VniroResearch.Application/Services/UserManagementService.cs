using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Common;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.Services;

public class UserManagementService(
    IAppDbContext db,
    IPasswordHasher passwordHasher,
    ICurrentUserService currentUser,
    AuditService audit)
{
    public Task<List<User>> GetUsersAsync(CancellationToken ct = default) =>
        db.Users.Include(u => u.Role).Include(u => u.Department).OrderBy(u => u.FullName).ToListAsync(ct);

    public Task<List<Role>> GetRolesAsync(CancellationToken ct = default) =>
        db.Roles.OrderBy(r => r.Name).ToListAsync(ct);

    public async Task<Result<User>> CreateUserAsync(
        string fullName,
        string position,
        string login,
        string password,
        Guid departmentId,
        Guid roleId,
        CancellationToken ct = default)
    {
        if (string.IsNullOrWhiteSpace(fullName) || string.IsNullOrWhiteSpace(login) || string.IsNullOrWhiteSpace(password))
            return Result<User>.Failure("ФИО, логин и пароль обязательны.");

        var normalizedLogin = login.Trim();
        if (await db.Users.AnyAsync(u => u.Login == normalizedLogin, ct))
            return Result<User>.Failure($"Пользователь с логином «{normalizedLogin}» уже существует.");

        var user = new User
        {
            FullName = fullName.Trim(),
            Position = position.Trim(),
            Login = normalizedLogin,
            PasswordHash = passwordHasher.Hash(password),
            DepartmentId = departmentId,
            RoleId = roleId,
            IsActive = true
        };

        db.Users.Add(user);
        await db.SaveChangesAsync(ct);
        await audit.LogAsync(currentUser.CurrentUser?.UserId, nameof(User), user.Id, AuditActionType.UserManage, null,
            new { Action = "Create", user.Login, user.FullName }, ct);

        return Result<User>.Success(user);
    }

    public async Task<Result> DeleteUserAsync(Guid userId, CancellationToken ct = default)
    {
        if (currentUser.CurrentUser?.UserId == userId)
            return Result.Failure("Нельзя удалить собственную учётную запись.");

        var user = await db.Users.FirstOrDefaultAsync(u => u.Id == userId, ct);
        if (user is null)
            return Result.Failure("Пользователь не найден.");

        user.IsActive = false;
        user.MarkDeleted();
        await db.SaveChangesAsync(ct);
        await audit.LogAsync(currentUser.CurrentUser?.UserId, nameof(User), user.Id, AuditActionType.UserManage, null,
            new { Action = "Delete", user.Login }, ct);

        return Result.Success();
    }
}
