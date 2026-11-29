using Microsoft.EntityFrameworkCore;
using VniroResearch.Domain.Entities;

namespace VniroResearch.Application.Interfaces;

public interface IAppDbContext
{
    DbSet<Organization> Organizations { get; }
    DbSet<Department> Departments { get; }
    DbSet<Role> Roles { get; }
    DbSet<User> Users { get; }
    DbSet<WaterBasin> WaterBasins { get; }
    DbSet<WaterBody> WaterBodies { get; }
    DbSet<FishSpecies> FishSpecies { get; }
    DbSet<Parasite> Parasites { get; }
    DbSet<OrganLocalization> OrganLocalizations { get; }
    DbSet<FishingGear> FishingGears { get; }
    DbSet<ResearchType> ResearchTypes { get; }
    DbSet<ResearchMethod> ResearchMethods { get; }
    DbSet<IndicatorDefinition> IndicatorDefinitions { get; }
    DbSet<SanitaryStatus> SanitaryStatuses { get; }

    DbSet<ResearchCard> ResearchCards { get; }
    DbSet<ResearchSamplingDate> ResearchSamplingDates { get; }
    DbSet<ResearchExecutor> ResearchExecutors { get; }
    DbSet<ResearchCardMethod> ResearchCardMethods { get; }
    DbSet<FishSample> FishSamples { get; }
    DbSet<ParasitologyFinding> ParasitologyFindings { get; }
    DbSet<IndicatorMeasurement> IndicatorMeasurements { get; }

    DbSet<DocumentTemplate> DocumentTemplates { get; }
    DbSet<GeneratedDocument> GeneratedDocuments { get; }
    DbSet<Attachment> Attachments { get; }
    DbSet<AuditLog> AuditLogs { get; }

    Task<int> SaveChangesAsync(CancellationToken cancellationToken = default);
}
