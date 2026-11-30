using System.Collections.ObjectModel;
using System.Globalization;
using System.IO;
using System.Text;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;

namespace VniroResearch.UI.ViewModels;

public partial class ProtocolEditorViewModel : ObservableObject
{
    private readonly IDocxGenerator _docxGenerator;
    private readonly ICurrentUserService _currentUserService;
    private readonly Guid _researchCardId;

    [ObservableProperty] private string _documentNumber = string.Empty;
    [ObservableProperty] private string _documentDateText = string.Empty;
    [ObservableProperty] private string _institutionFullName = string.Empty;
    [ObservableProperty] private string _organizationName = string.Empty;
    [ObservableProperty] private string _departmentName = string.Empty;
    [ObservableProperty] private string _organizationAddress = string.Empty;
    [ObservableProperty] private string _samplingPlace = string.Empty;
    [ObservableProperty] private string _samplingDatesText = string.Empty;
    [ObservableProperty] private string _methodsText = string.Empty;
    [ObservableProperty] private string _researchMaterialText = string.Empty;
    [ObservableProperty] private int _examinedCount;
    [ObservableProperty] private string _examinedCountText = string.Empty;
    [ObservableProperty] private string _analysisDatesText = string.Empty;
    [ObservableProperty] private string _clinicalSummary = string.Empty;
    [ObservableProperty] private string _parasitologySummary = string.Empty;
    [ObservableProperty] private string _tableCaption = string.Empty;
    [ObservableProperty] private string _conclusion = string.Empty;
    [ObservableProperty] private string _additionalNotes = string.Empty;
    [ObservableProperty] private string _literatureText = string.Empty;
    [ObservableProperty] private string _equipmentText = string.Empty;
    [ObservableProperty] private string _executorTitle = string.Empty;
    [ObservableProperty] private string _executorName = string.Empty;
    [ObservableProperty] private string _copiesCountText = string.Empty;
    [ObservableProperty] private string _livePreviewText = string.Empty;
    [ObservableProperty] private ProtocolTableRowDto? _selectedRow;

    public ObservableCollection<ProtocolTableRowDto> Rows { get; } = [];

    public ProtocolEditorViewModel(ProtocolDraftDto draft, IDocxGenerator docxGenerator, ICurrentUserService currentUserService)
    {
        _docxGenerator = docxGenerator;
        _currentUserService = currentUserService;
        _researchCardId = draft.ResearchCardId;

        DocumentNumber = draft.DocumentNumber;
        DocumentDateText = draft.DocumentDate.ToString("dd.MM.yyyy");
        InstitutionFullName = draft.InstitutionFullName;
        OrganizationName = draft.OrganizationName;
        DepartmentName = draft.DepartmentName;
        OrganizationAddress = draft.OrganizationAddress;
        SamplingPlace = draft.SamplingPlace;
        SamplingDatesText = draft.SamplingDatesText;
        MethodsText = draft.MethodsText;
        ResearchMaterialText = draft.ResearchMaterialText;
        ExaminedCount = draft.ExaminedCount;
        ExaminedCountText = string.IsNullOrWhiteSpace(draft.ExaminedCountText) ? $"{draft.ExaminedCount} экз." : draft.ExaminedCountText;
        AnalysisDatesText = draft.AnalysisDatesText;
        ClinicalSummary = draft.ClinicalSummary;
        ParasitologySummary = draft.ParasitologySummary;
        TableCaption = draft.TableCaption;
        Conclusion = draft.Conclusion;
        AdditionalNotes = draft.AdditionalNotes;
        LiteratureText = draft.LiteratureText;
        EquipmentText = draft.EquipmentText;
        ExecutorTitle = draft.ExecutorTitle;
        ExecutorName = draft.ExecutorName;
        CopiesCountText = draft.CopiesCountText;

        foreach (var row in draft.Rows)
            Rows.Add(row);

        RefreshPreview();
    }

    partial void OnDocumentNumberChanged(string value) => RefreshPreview();
    partial void OnDocumentDateTextChanged(string value) => RefreshPreview();
    partial void OnInstitutionFullNameChanged(string value) => RefreshPreview();
    partial void OnOrganizationNameChanged(string value) => RefreshPreview();
    partial void OnDepartmentNameChanged(string value) => RefreshPreview();
    partial void OnOrganizationAddressChanged(string value) => RefreshPreview();
    partial void OnSamplingPlaceChanged(string value) => RefreshPreview();
    partial void OnSamplingDatesTextChanged(string value) => RefreshPreview();
    partial void OnMethodsTextChanged(string value) => RefreshPreview();
    partial void OnResearchMaterialTextChanged(string value) => RefreshPreview();
    partial void OnExaminedCountChanged(int value) => RefreshPreview();
    partial void OnExaminedCountTextChanged(string value) => RefreshPreview();
    partial void OnAnalysisDatesTextChanged(string value) => RefreshPreview();
    partial void OnClinicalSummaryChanged(string value) => RefreshPreview();
    partial void OnParasitologySummaryChanged(string value) => RefreshPreview();
    partial void OnTableCaptionChanged(string value) => RefreshPreview();
    partial void OnConclusionChanged(string value) => RefreshPreview();
    partial void OnAdditionalNotesChanged(string value) => RefreshPreview();
    partial void OnLiteratureTextChanged(string value) => RefreshPreview();
    partial void OnEquipmentTextChanged(string value) => RefreshPreview();
    partial void OnExecutorTitleChanged(string value) => RefreshPreview();
    partial void OnExecutorNameChanged(string value) => RefreshPreview();
    partial void OnCopiesCountTextChanged(string value) => RefreshPreview();

    [RelayCommand]
    private void AddRow()
    {
        var row = new ProtocolTableRowDto { FishSpecies = "Вид рыбы", FishAge = "-", ParasiteName = "-" };
        Rows.Add(row);
        SelectedRow = row;
        RefreshPreview();
    }

    [RelayCommand]
    private void DeleteSelectedRow()
    {
        if (SelectedRow is null) return;
        Rows.Remove(SelectedRow);
        SelectedRow = Rows.FirstOrDefault();
        RefreshPreview();
    }

    [RelayCommand]
    private void MoveRowUp()
    {
        if (SelectedRow is null) return;
        var idx = Rows.IndexOf(SelectedRow);
        if (idx <= 0) return;
        Rows.Move(idx, idx - 1);
        RefreshPreview();
    }

    [RelayCommand]
    private void MoveRowDown()
    {
        if (SelectedRow is null) return;
        var idx = Rows.IndexOf(SelectedRow);
        if (idx < 0 || idx >= Rows.Count - 1) return;
        Rows.Move(idx, idx + 1);
        RefreshPreview();
    }

    public void RefreshPreview()
    {
        var sb = new StringBuilder();
        if (!string.IsNullOrWhiteSpace(InstitutionFullName))
            sb.AppendLine(InstitutionFullName);
        sb.AppendLine(OrganizationName);
        sb.AppendLine(DepartmentName);
        if (!string.IsNullOrWhiteSpace(OrganizationAddress))
            sb.AppendLine(OrganizationAddress);
        sb.AppendLine(new string('─', 56));
        sb.AppendLine(string.IsNullOrWhiteSpace(DocumentNumber)
            ? $"ПРОТОКОЛ от {DocumentDateText} г."
            : $"ПРОТОКОЛ № {DocumentNumber} от {DocumentDateText} г.");
        sb.AppendLine("ихтиопатологических исследований");
        sb.AppendLine(new string('─', 56));
        sb.AppendLine($"Место отбора материала: {SamplingPlace}");
        sb.AppendLine($"Дата отбора проб: {SamplingDatesText}");
        sb.AppendLine($"Методы исследования: {MethodsText}");
        if (!string.IsNullOrWhiteSpace(ResearchMaterialText))
            sb.AppendLine($"Материал для исследования: {ResearchMaterialText}");
        sb.AppendLine($"Количество исследованных рыб: {ExaminedCountText}");
        if (!string.IsNullOrWhiteSpace(AnalysisDatesText))
            sb.AppendLine($"Дата анализа: {AnalysisDatesText}");
        if (!string.IsNullOrWhiteSpace(ClinicalSummary))
            sb.AppendLine($"\nРезультаты исследований. Клинический анализ.\n{ClinicalSummary}");
        if (!string.IsNullOrWhiteSpace(ParasitologySummary))
            sb.AppendLine($"\nПаразитологический анализ. {ParasitologySummary}");

        sb.AppendLine($"\n{TableCaption}:");
        string? lastDate = null;
        foreach (var r in Rows)
        {
            if (!string.IsNullOrWhiteSpace(r.GroupDate) && r.GroupDate != lastDate)
            {
                lastDate = r.GroupDate;
                sb.AppendLine($"  [{lastDate}]");
            }
            sb.AppendLine($"  • {r.FishSpecies} ({r.FishAge}) | {r.ParasiteName} | ЭИ: {r.Extensity} | ИИ: {r.Intensity} | АИ: {r.Amplitude}");
        }

        if (!string.IsNullOrWhiteSpace(Conclusion))
            sb.AppendLine($"\nЗаключение.\n{Conclusion}");
        if (!string.IsNullOrWhiteSpace(AdditionalNotes))
            sb.AppendLine($"\nПримечания и правки.\n{AdditionalNotes}");
        if (!string.IsNullOrWhiteSpace(LiteratureText))
            sb.AppendLine($"\nЛитература:\n{LiteratureText}");
        if (!string.IsNullOrWhiteSpace(EquipmentText))
            sb.AppendLine($"\nИспользуемое оборудование: {EquipmentText}");
        if (!string.IsNullOrWhiteSpace(ExecutorTitle) || !string.IsNullOrWhiteSpace(ExecutorName))
            sb.AppendLine($"\n{ExecutorTitle}   {ExecutorName}");
        if (!string.IsNullOrWhiteSpace(CopiesCountText))
            sb.AppendLine($"\n{CopiesCountText}");
        sb.AppendLine("Окончание протокола");

        LivePreviewText = sb.ToString();
    }

    public ProtocolDraftDto BuildDraft()
    {
        var docDate = DateOnly.TryParseExact(DocumentDateText, "dd.MM.yyyy", CultureInfo.InvariantCulture, DateTimeStyles.None, out var parsed)
            ? parsed
            : DateOnly.FromDateTime(DateTime.Now);

        return new ProtocolDraftDto
        {
            ResearchCardId = _researchCardId,
            DocumentNumber = DocumentNumber,
            DocumentDate = docDate,
            InstitutionFullName = InstitutionFullName,
            OrganizationName = OrganizationName,
            DepartmentName = DepartmentName,
            OrganizationAddress = OrganizationAddress,
            SamplingPlace = SamplingPlace,
            SamplingDatesText = SamplingDatesText,
            MethodsText = MethodsText,
            ResearchMaterialText = ResearchMaterialText,
            ExaminedCount = ExaminedCount,
            ExaminedCountText = ExaminedCountText,
            AnalysisDatesText = AnalysisDatesText,
            ClinicalSummary = ClinicalSummary,
            ParasitologySummary = ParasitologySummary,
            TableCaption = TableCaption,
            Conclusion = Conclusion,
            AdditionalNotes = AdditionalNotes,
            LiteratureText = LiteratureText,
            EquipmentText = EquipmentText,
            ExecutorTitle = ExecutorTitle,
            ExecutorName = ExecutorName,
            CopiesCountText = CopiesCountText,
            Rows = [.. Rows]
        };
    }

    public async Task ExportDocxAsync(string outputPath)
    {
        var userId = _currentUserService.CurrentUser?.UserId ?? Guid.Empty;
        var generated = await _docxGenerator.GenerateProtocolFromDraftAsync(BuildDraft(), userId);
        await File.WriteAllBytesAsync(outputPath, generated.DocumentBinary);
    }
}
