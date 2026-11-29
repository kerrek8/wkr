using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.DTOs;

public class SaveResearchCardDto
{
    public Guid? Id { get; set; }
    public string Title { get; set; } = string.Empty;
    public Guid ResearchTypeId { get; set; }
    public Guid DepartmentId { get; set; }
    public Guid WaterBodyId { get; set; }
    public Guid? FishingGearId { get; set; }
    public string? CatchPeriodText { get; set; }
    public DateOnly? CatchDateStart { get; set; }
    public DateOnly? CatchDateEnd { get; set; }
    public DateOnly? AnalysisDateStart { get; set; }
    public DateOnly? AnalysisDateEnd { get; set; }
    public string? ClinicalSummary { get; set; }
    public string? Conclusion { get; set; }

    public List<DateOnly> SamplingDates { get; set; } = [];
    public List<Guid> ExecutorUserIds { get; set; } = [];
    public List<Guid> MethodIds { get; set; } = [];
    public List<FishSampleDto> FishSamples { get; set; } = [];
}

public class FishSampleDto
{
    public Guid FishSpeciesId { get; set; }
    public Guid? SanitaryStatusId { get; set; }
    public string? FishAge { get; set; }
    public int ExaminedCount { get; set; }
    public string? SampleWeightOrSize { get; set; }
    public bool ParasitesInMusclesAbsent { get; set; }
    public List<ParasitologyFindingDto> Findings { get; set; } = [];
    public List<IndicatorMeasurementDto> Measurements { get; set; } = [];
}

public class ParasitologyFindingDto
{
    public Guid ParasiteId { get; set; }
    public Guid? LocalizationId { get; set; }
    public int? InfectedCount { get; set; }
    public decimal? ExtensityPercent { get; set; }
    public decimal? IntensityMean { get; set; }
    public int? AmplitudeMin { get; set; }
    public int? AmplitudeMax { get; set; }
    public decimal? AbundanceIndex { get; set; }
    public decimal? AverageNumber { get; set; }
}

public class IndicatorMeasurementDto
{
    public Guid IndicatorId { get; set; }
    public ValueQualifier ValueQualifier { get; set; } = ValueQualifier.Exact;
    public decimal? NumericValue { get; set; }
    public decimal? UncertaintyValue { get; set; }
    public string? RawDisplayValue { get; set; }
}
