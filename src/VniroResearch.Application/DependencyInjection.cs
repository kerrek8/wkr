using Microsoft.Extensions.DependencyInjection;
using VniroResearch.Application.Interfaces;
using VniroResearch.Application.Services;

namespace VniroResearch.Application;

public static class DependencyInjection
{
    public static IServiceCollection AddApplication(this IServiceCollection services)
    {
        services.AddSingleton<ICurrentUserService, CurrentUserService>();
        services.AddScoped<AuthService>();
        services.AddScoped<AuditService>();
        return services;
    }
}
