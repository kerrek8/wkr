using Microsoft.EntityFrameworkCore;
using Microsoft.EntityFrameworkCore.Design;

namespace VniroResearch.Infrastructure.Persistence;

/// <summary>
/// Фабрика контекста БД для генерации миграций EF Core (PostgreSQL) в design-time.
/// </summary>
public class AppDbContextFactory : IDesignTimeDbContextFactory<AppDbContext>
{
    public AppDbContext CreateDbContext(string[] args)
    {
        var optionsBuilder = new DbContextOptionsBuilder<AppDbContext>();
        optionsBuilder.UseNpgsql("Host=localhost;Port=5432;Database=vniro_research;Username=postgres;Password=postgres");
        return new AppDbContext(optionsBuilder.Options);
    }
}
