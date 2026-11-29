using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.DTOs;

public class ImportBatchPreview
{
    public List<string> SourceFiles { get; set; } = [];
    public List<ImportedRowDto> Rows { get; set; } = [];
    public List<string> Warnings { get; set; } = [];
}

public class ImportedRowDto
{
    public string SourceFile { get; set; } = string.Empty;
    public int RowNumber { get; set; }
    public string OrganizationName { get; set; } = string.Empty;
    public string? ZoneNumber { get; set; }
    public string? SubzoneNumber { get; set; }
    public string WaterBodyName { get; set; } = string.Empty;
    public string CatchPeriodText { get; set; } = string.Empty;
    public string FishSpeciesName { get; set; } = string.Empty;
    public int? ExaminedCount { get; set; }
    public string? SanitaryStatusText { get; set; }
    public Dictionary<string, ParsedIndicatorValue> Indicators { get; set; } = new(StringComparer.OrdinalIgnoreCase);
    public List<ParsedParasiteDto> Parasites { get; set; } = [];
    public string RawParasitesText { get; set; } = string.Empty;
}

public class ParsedIndicatorValue
{
    public ValueQualifier Qualifier { get; set; } = ValueQualifier.Exact;
    public decimal? NumericValue { get; set; }
    public decimal? UncertaintyValue { get; set; }
    public string RawText { get; set; } = string.Empty;
}

public class ParsedParasiteDto
{
    public string ParasiteName { get; set; } = string.Empty;
    public string? Localization { get; set; }
    public decimal? ExtensityPercent { get; set; }
    public decimal? IntensityMean { get; set; }
    public int? AmplitudeMin { get; set; }
    public int? AmplitudeMax { get; set; }
    public decimal? AbundanceIndex { get; set; }
    public decimal? AverageNumber { get; set; }
}

public class ImportCommitResult
{
    public int ImportedCardsCount { get; set; }
    public int SkippedDuplicatesCount { get; set; }
}
