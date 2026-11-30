namespace VniroResearch.Application.DTOs;

public class ProtocolDraftDto
{
    public Guid ResearchCardId { get; set; }
    public string DocumentNumber { get; set; } = string.Empty;
    public DateOnly DocumentDate { get; set; } = DateOnly.FromDateTime(DateTime.Now);
    public string OrganizationName { get; set; } = string.Empty;
    public string DepartmentName { get; set; } = string.Empty;
    public string SamplingPlace { get; set; } = string.Empty;
    public string SamplingDatesText { get; set; } = string.Empty;
    public string MethodsText { get; set; } = string.Empty;
    public int ExaminedCount { get; set; }
    public string ClinicalSummary { get; set; } = string.Empty;
    public string Conclusion { get; set; } = string.Empty;
    public List<ProtocolTableRowDto> Rows { get; set; } = [];
}

public class ProtocolTableRowDto
{
    public string FishSpecies { get; set; } = string.Empty;
    public string FishAge { get; set; } = "-";
    public string ParasiteName { get; set; } = string.Empty;
    public string Extensity { get; set; } = "-";
    public string Intensity { get; set; } = "-";
    public string Amplitude { get; set; } = "-";
}
