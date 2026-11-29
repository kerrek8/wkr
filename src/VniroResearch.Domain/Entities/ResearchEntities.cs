using VniroResearch.Domain.Common;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Domain.Entities;

/// <summary>
/// Карточка научно-исследовательской работы (основная сущность).
/// </summary>
public class ResearchCard : BaseEntity
{
    public Guid ResearchTypeId { get; set; }
    public ResearchType? ResearchType { get; set; }

    public Guid DepartmentId { get; set; }
    public Department? Department { get; set; }

    public Guid WaterBodyId { get; set; }
    public WaterBody? WaterBody { get; set; }

    public Guid? FishingGearId { get; set; }
    public FishingGear? FishingGear { get; set; }

    public Guid AuthorUserId { get; set; }
    public User? AuthorUser { get; set; }

    public Guid? ReviewerUserId { get; set; }
    public User? ReviewerUser { get; set; }

    public string Title { get; set; } = string.Empty;
    public ResearchStatus Status { get; set; } = ResearchStatus.Draft;

    public string? CatchPeriodText { get; set; }
    public DateOnly? CatchDateStart { get; set; }
    public DateOnly? CatchDateEnd { get; set; }
    public DateOnly? AnalysisDateStart { get; set; }
    public DateOnly? AnalysisDateEnd { get; set; }

    public string? ClinicalSummary { get; set; }
    public string? Conclusion { get; set; }
    public string? ReviewComment { get; set; }

    public ICollection<ResearchSamplingDate> SamplingDates { get; set; } = [];
    public ICollection<ResearchExecutor> Executors { get; set; } = [];
    public ICollection<ResearchCardMethod> Methods { get; set; } = [];
    public ICollection<FishSample> FishSamples { get; set; } = [];
    public ICollection<Attachment> Attachments { get; set; } = [];
    public ICollection<GeneratedDocument> GeneratedDocuments { get; set; } = [];
}

/// <summary>
/// Дата отбора проб в рамках карточки исследования (устранение 1НФ/4НФ для множественных дат).
/// </summary>
public class ResearchSamplingDate
{
    public Guid ResearchCardId { get; set; }
    public ResearchCard? ResearchCard { get; set; }
    public DateOnly SamplingDate { get; set; }
    public string? Note { get; set; }
}

/// <summary>
/// Связь многие-ко-многим между карточкой исследования и исполнителями (4НФ).
/// </summary>
public class ResearchExecutor
{
    public Guid ResearchCardId { get; set; }
    public ResearchCard? ResearchCard { get; set; }
    public Guid UserId { get; set; }
    public User? User { get; set; }
    public bool IsResponsible { get; set; }
}

/// <summary>
/// Связь многие-ко-многим между карточкой исследования и методиками (4НФ).
/// </summary>
public class ResearchCardMethod
{
    public Guid ResearchCardId { get; set; }
    public ResearchCard? ResearchCard { get; set; }
    public Guid MethodId { get; set; }
    public ResearchMethod? Method { get; set; }
}

/// <summary>
/// Выборка/партия рыб определенного вида в рамках исследования.
/// </summary>
public class FishSample : BaseEntity
{
    public Guid ResearchCardId { get; set; }
    public ResearchCard? ResearchCard { get; set; }

    public Guid FishSpeciesId { get; set; }
    public FishSpecies? FishSpecies { get; set; }

    public Guid? SanitaryStatusId { get; set; }
    public SanitaryStatus? SanitaryStatus { get; set; }

    public string? FishAge { get; set; }
    public int ExaminedCount { get; set; }
    public string? SampleWeightOrSize { get; set; }
    public bool ParasitesInMusclesAbsent { get; set; }

    public ICollection<ParasitologyFinding> ParasitologyFindings { get; set; } = [];
    public ICollection<IndicatorMeasurement> IndicatorMeasurements { get; set; } = [];
}

/// <summary>
/// Результат паразитологического анализа выборки рыбы (4НФ).
/// </summary>
public class ParasitologyFinding : BaseEntity
{
    public Guid FishSampleId { get; set; }
    public FishSample? FishSample { get; set; }

    public Guid ParasiteId { get; set; }
    public Parasite? Parasite { get; set; }

    public Guid? LocalizationId { get; set; }
    public OrganLocalization? Localization { get; set; }

    public int? InfectedCount { get; set; }
    public decimal? ExtensityPercent { get; set; }
    public decimal? IntensityMean { get; set; }
    public int? AmplitudeMin { get; set; }
    public int? AmplitudeMax { get; set; }
    public decimal? AbundanceIndex { get; set; }
    public decimal? AverageNumber { get; set; }
}

/// <summary>
/// Химическое или радиологическое измерение выборки рыбы (4НФ).
/// </summary>
public class IndicatorMeasurement : BaseEntity
{
    public Guid FishSampleId { get; set; }
    public FishSample? FishSample { get; set; }

    public Guid IndicatorId { get; set; }
    public IndicatorDefinition? Indicator { get; set; }

    public ValueQualifier ValueQualifier { get; set; } = ValueQualifier.Exact;
    public decimal? NumericValue { get; set; }
    public decimal? UncertaintyValue { get; set; }
    public string? RawDisplayValue { get; set; }
}
