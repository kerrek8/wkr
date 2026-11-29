using System.Linq.Expressions;
using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Common;
using VniroResearch.Domain.Entities;

namespace VniroResearch.Infrastructure.Persistence;

/// <summary>
/// Контекст базы данных EF Core с поддержкой 4НФ, глобальной фильтрации мягко удалённых записей и UTC-меток.
/// </summary>
public class AppDbContext(DbContextOptions<AppDbContext> options) : DbContext(options), IAppDbContext
{
    public DbSet<Organization> Organizations => Set<Organization>();
    public DbSet<Department> Departments => Set<Department>();
    public DbSet<Role> Roles => Set<Role>();
    public DbSet<User> Users => Set<User>();
    public DbSet<WaterBasin> WaterBasins => Set<WaterBasin>();
    public DbSet<WaterBody> WaterBodies => Set<WaterBody>();
    public DbSet<FishSpecies> FishSpecies => Set<FishSpecies>();
    public DbSet<Parasite> Parasites => Set<Parasite>();
    public DbSet<OrganLocalization> OrganLocalizations => Set<OrganLocalization>();
    public DbSet<FishingGear> FishingGears => Set<FishingGear>();
    public DbSet<ResearchType> ResearchTypes => Set<ResearchType>();
    public DbSet<ResearchMethod> ResearchMethods => Set<ResearchMethod>();
    public DbSet<IndicatorDefinition> IndicatorDefinitions => Set<IndicatorDefinition>();
    public DbSet<SanitaryStatus> SanitaryStatuses => Set<SanitaryStatus>();

    public DbSet<ResearchCard> ResearchCards => Set<ResearchCard>();
    public DbSet<ResearchSamplingDate> ResearchSamplingDates => Set<ResearchSamplingDate>();
    public DbSet<ResearchExecutor> ResearchExecutors => Set<ResearchExecutor>();
    public DbSet<ResearchCardMethod> ResearchCardMethods => Set<ResearchCardMethod>();
    public DbSet<FishSample> FishSamples => Set<FishSample>();
    public DbSet<ParasitologyFinding> ParasitologyFindings => Set<ParasitologyFinding>();
    public DbSet<IndicatorMeasurement> IndicatorMeasurements => Set<IndicatorMeasurement>();

    public DbSet<DocumentTemplate> DocumentTemplates => Set<DocumentTemplate>();
    public DbSet<GeneratedDocument> GeneratedDocuments => Set<GeneratedDocument>();
    public DbSet<Attachment> Attachments => Set<Attachment>();
    public DbSet<AuditLog> AuditLogs => Set<AuditLog>();

    protected override void OnModelCreating(ModelBuilder modelBuilder)
    {
        base.OnModelCreating(modelBuilder);
        modelBuilder.ApplyConfigurationsFromAssembly(typeof(AppDbContext).Assembly);

        foreach (var entityType in modelBuilder.Model.GetEntityTypes())
        {
            if (typeof(BaseEntity).IsAssignableFrom(entityType.ClrType))
            {
                var parameter = Expression.Parameter(entityType.ClrType, "e");
                var prop = Expression.Property(parameter, nameof(BaseEntity.IsDeleted));
                var filter = Expression.Lambda(Expression.Not(prop), parameter);
                entityType.SetQueryFilter(filter);
            }
        }
    }

    public override Task<int> SaveChangesAsync(CancellationToken cancellationToken = default)
    {
        var now = DateTime.UtcNow;
        foreach (var entry in ChangeTracker.Entries<BaseEntity>())
        {
            if (entry.State == EntityState.Added)
            {
                entry.Entity.CreatedAtUtc = now;
                entry.Entity.UpdatedAtUtc = now;
            }
            else if (entry.State == EntityState.Modified)
            {
                entry.Entity.UpdatedAtUtc = now;
                if (entry.Entity.IsDeleted && entry.Entity.DeletedAtUtc is null)
                {
                    entry.Entity.DeletedAtUtc = now;
                }
            }
        }

        return base.SaveChangesAsync(cancellationToken);
    }
}
