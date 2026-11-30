using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.DTOs;

public class SearchFilterDto
{
    public string? QueryText { get; set; }
    public int? CatchYear { get; set; }
    public string? CatchYearText { get; set; }
    public Guid? WaterBasinId { get; set; }
    public Guid? WaterBodyId { get; set; }
    public Guid? FishSpeciesId { get; set; }
    public Guid? DepartmentId { get; set; }
    public Guid? AuthorUserId { get; set; }
    public ResearchStatus? Status { get; set; }
}

public class ResearchSearchItemDto
{
    public Guid Id { get; set; }
    public string Title { get; set; } = string.Empty;
    public string WaterBodyName { get; set; } = string.Empty;
    public string District { get; set; } = string.Empty;
    public string CatchPeriod { get; set; } = string.Empty;
    public string FishSpeciesList { get; set; } = string.Empty;
    public string ParasitesSummary { get; set; } = string.Empty;
    public string AuthorName { get; set; } = string.Empty;
    public ResearchStatus Status { get; set; }

    public string StatusDisplay => Status switch
    {
        ResearchStatus.Draft => "Черновик",
        ResearchStatus.InReview => "На проверке",
        ResearchStatus.Approved => "Утверждено",
        ResearchStatus.Archived => "Архив",
        _ => Status.ToString()
    };
}

public class SummaryStatItem
{
    public string Label { get; set; } = string.Empty;
    public int Count { get; set; }
}

public class SummaryStatsDto
{
    public int TotalCards { get; set; }
    public int TotalSamples { get; set; }
    public List<SummaryStatItem> ByStatus { get; set; } = [];
    public List<SummaryStatItem> ByBasin { get; set; } = [];
    public List<SummaryStatItem> TopFishSpecies { get; set; } = [];
}
