using Microsoft.EntityFrameworkCore;
using Microsoft.EntityFrameworkCore.Metadata.Builders;
using VniroResearch.Domain.Entities;

namespace VniroResearch.Infrastructure.Persistence.Configurations;

public class UserConfiguration : IEntityTypeConfiguration<User>
{
    public void Configure(EntityTypeBuilder<User> builder)
    {
        builder.HasIndex(u => u.Login).IsUnique();
        builder.Property(u => u.Login).HasMaxLength(100).IsRequired();
        builder.Property(u => u.FullName).HasMaxLength(200).IsRequired();
    }
}

public class ResearchCardConfiguration : IEntityTypeConfiguration<ResearchCard>
{
    public void Configure(EntityTypeBuilder<ResearchCard> builder)
    {
        builder.Property(c => c.Title).HasMaxLength(300).IsRequired();

        builder.HasOne(c => c.AuthorUser)
            .WithMany()
            .HasForeignKey(c => c.AuthorUserId)
            .OnDelete(DeleteBehavior.Restrict);

        builder.HasOne(c => c.ReviewerUser)
            .WithMany()
            .HasForeignKey(c => c.ReviewerUserId)
            .OnDelete(DeleteBehavior.Restrict);
    }
}

public class ResearchSamplingDateConfiguration : IEntityTypeConfiguration<ResearchSamplingDate>
{
    public void Configure(EntityTypeBuilder<ResearchSamplingDate> builder)
    {
        builder.HasKey(x => new { x.ResearchCardId, x.SamplingDate });
        builder.HasOne(x => x.ResearchCard)
            .WithMany(c => c.SamplingDates)
            .HasForeignKey(x => x.ResearchCardId)
            .OnDelete(DeleteBehavior.Cascade);
    }
}

public class ResearchExecutorConfiguration : IEntityTypeConfiguration<ResearchExecutor>
{
    public void Configure(EntityTypeBuilder<ResearchExecutor> builder)
    {
        builder.HasKey(x => new { x.ResearchCardId, x.UserId });
        builder.HasOne(x => x.ResearchCard)
            .WithMany(c => c.Executors)
            .HasForeignKey(x => x.ResearchCardId)
            .OnDelete(DeleteBehavior.Cascade);
        builder.HasOne(x => x.User)
            .WithMany()
            .HasForeignKey(x => x.UserId)
            .OnDelete(DeleteBehavior.Restrict);
    }
}

public class ResearchCardMethodConfiguration : IEntityTypeConfiguration<ResearchCardMethod>
{
    public void Configure(EntityTypeBuilder<ResearchCardMethod> builder)
    {
        builder.HasKey(x => new { x.ResearchCardId, x.MethodId });
        builder.HasOne(x => x.ResearchCard)
            .WithMany(c => c.Methods)
            .HasForeignKey(x => x.ResearchCardId)
            .OnDelete(DeleteBehavior.Cascade);
        builder.HasOne(x => x.Method)
            .WithMany()
            .HasForeignKey(x => x.MethodId)
            .OnDelete(DeleteBehavior.Restrict);
    }
}

public class IndicatorDefinitionConfiguration : IEntityTypeConfiguration<IndicatorDefinition>
{
    public void Configure(EntityTypeBuilder<IndicatorDefinition> builder)
    {
        builder.HasIndex(i => i.Code).IsUnique();
        builder.Property(i => i.DefaultPdk).HasPrecision(18, 6);
    }
}

public class ParasitologyFindingConfiguration : IEntityTypeConfiguration<ParasitologyFinding>
{
    public void Configure(EntityTypeBuilder<ParasitologyFinding> builder)
    {
        builder.Property(p => p.ExtensityPercent).HasPrecision(10, 4);
        builder.Property(p => p.IntensityMean).HasPrecision(12, 4);
        builder.Property(p => p.AbundanceIndex).HasPrecision(12, 4);
        builder.Property(p => p.AverageNumber).HasPrecision(12, 4);
    }
}

public class IndicatorMeasurementConfiguration : IEntityTypeConfiguration<IndicatorMeasurement>
{
    public void Configure(EntityTypeBuilder<IndicatorMeasurement> builder)
    {
        builder.Property(m => m.NumericValue).HasPrecision(18, 6);
        builder.Property(m => m.UncertaintyValue).HasPrecision(18, 6);
    }
}
