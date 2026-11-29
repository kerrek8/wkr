using Microsoft.EntityFrameworkCore;
using Microsoft.Extensions.DependencyInjection;
using VniroResearch.Application.Interfaces;
using VniroResearch.Infrastructure.Documents;
using VniroResearch.Infrastructure.Persistence;
using VniroResearch.Infrastructure.Security;

namespace VniroResearch.Infrastructure;

public static class DependencyInjection
{
    public static IServiceCollection AddInfrastructure(this IServiceCollection services, string connectionString)
    {
        services.AddDbContext<AppDbContext>(options =>
            options.UseNpgsql(connectionString));

        services.AddScoped<IAppDbContext>(sp => sp.GetRequiredService<AppDbContext>());
        services.AddSingleton<IPasswordHasher, BcryptPasswordHasher>();
        services.AddScoped<IDocxGenerator, OpenXmlDocxGenerator>();
        services.AddScoped<IDocxBatchImporter, OpenXmlAppendixImporter>();
        services.AddScoped<IExcelExportService, ClosedXmlExportService>();

        return services;
    }
}
