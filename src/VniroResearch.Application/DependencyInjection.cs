using Microsoft.Extensions.DependencyInjection;
using VniroResearch.Application.Interfaces;
using VniroResearch.Application.Services;

namespace VniroResearch.Application;

public static class DependencyInjection
{
    public static IServiceCollection AddApplication(this IServiceCollection services)
    {
        services.AddSingleton<ICurrentUserService, CurrentUserService>();
        services.AddSingleton<ISelectedCardContext, SelectedCardContext>();
        services.AddScoped<AuthService>();
        services.AddScoped<AuditService>();
        services.AddScoped<ResearchCardService>();
        services.AddScoped<AttachmentService>();
        services.AddScoped<DictionaryService>();
        services.AddScoped<SearchAndAnalyticsService>();
        services.AddScoped<UserManagementService>();
        return services;
    }
}
