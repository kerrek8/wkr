namespace VniroResearch.Application.DTOs;

public class ProtocolDraftDto
{
    public Guid ResearchCardId { get; set; }
    public string DocumentNumber { get; set; } = string.Empty;
    public DateOnly DocumentDate { get; set; } = DateOnly.FromDateTime(DateTime.Now);
    public string InstitutionFullName { get; set; } =
        "Федеральное государственное бюджетное научное учреждение\n«Всероссийский научно-исследовательский институт рыбного хозяйства и океанографии»\nФГБНУ «ВНИРО»";
    public string OrganizationName { get; set; } = string.Empty;
    public string DepartmentName { get; set; } = string.Empty;
    public string OrganizationAddress { get; set; } = "Адрес: 625023, г. Тюмень, ул. Одесская, 33, оф. 101, 102";
    public string SamplingPlace { get; set; } = string.Empty;
    public string SamplingDatesText { get; set; } = string.Empty;
    public string MethodsText { get; set; } = string.Empty;
    public string ResearchMaterialText { get; set; } = string.Empty;
    public int ExaminedCount { get; set; }
    public string ExaminedCountText { get; set; } = string.Empty;
    public string AnalysisDatesText { get; set; } = string.Empty;
    public string ClinicalSummary { get; set; } = string.Empty;
    public string ParasitologySummary { get; set; } = string.Empty;
    public string TableCaption { get; set; } = "Таблица 1 – Зараженность рыб";
    public string Conclusion { get; set; } = string.Empty;
    public string AdditionalNotes { get; set; } = string.Empty;
    public string LiteratureText { get; set; } = "Быховская-Павловская И.Е. Паразиты рыб: руководство по изучению. Л.: Наука, 1985. 121 с.";
    public string EquipmentText { get; set; } = "Микроскоп биологический «Альтами», стереоскопический микроскоп «Альтами», хирургический набор для глазных операций, набор хирургических инструментов, стекла предметные, покровные, препаровальные иглы, линейка, пипетки и др.";
    public string ExecutorTitle { get; set; } = "Исполнитель:\nЗаведующий лаборатории диагностики и молекулярно-генетического анализа\nТюменского филиала ФГБНУ «ВНИРО»";
    public string ExecutorName { get; set; } = string.Empty;
    public string CopiesCountText { get; set; } = "Протокол подготовлен в 1 экземпляре";
    public List<ProtocolTableRowDto> Rows { get; set; } = [];
}

public class ProtocolTableRowDto
{
    public string GroupDate { get; set; } = string.Empty;
    public string FishSpecies { get; set; } = string.Empty;
    public string FishAge { get; set; } = "-";
    public string ParasiteName { get; set; } = string.Empty;
    public string Extensity { get; set; } = "-";
    public string Intensity { get; set; } = "-";
    public string Amplitude { get; set; } = "-";
}
