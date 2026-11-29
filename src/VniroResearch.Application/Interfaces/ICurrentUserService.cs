using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.Interfaces;

public record UserSession(Guid UserId, string Login, string FullName, Guid DepartmentId, UserRoleCode Role);

public interface ICurrentUserService
{
    UserSession? CurrentUser { get; }
    void SetSession(UserSession? session);
    bool IsInRole(UserRoleCode role);
}
