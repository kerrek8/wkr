using System.Collections.ObjectModel;
using System.IO;
using System.Text;
using CommunityToolkit.Mvvm.ComponentModel;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;

namespace VniroResearch.UI.ViewModels;

public partial class ProtocolEditorViewModel : ObservableObject
{
    private readonly IDocxGenerator _docxGenerator;
    private readonly ICurrentUserService _currentUserService;
    private readonly Guid _researchCardId;

    [ObservableProperty] private string _documentNumber = string.Empty;
    [ObservableProperty] private string _organizationName = string.Empty;
    [ObservableProperty] private string _departmentName = string.Empty;
    [ObservableProperty] private string _samplingPlace = string.Empty;
    [ObservableProperty] private string _samplingDatesText = string.Empty;
    [ObservableProperty] private string _methodsText = string.Empty;
    [ObservableProperty] private int _examinedCount;
    [ObservableProperty] private string _clinicalSummary = string.Empty;
    [ObservableProperty] private string _conclusion = string.Empty;
    [ObservableProperty] private string _livePreviewText = string.Empty;

    public ObservableCollection<ProtocolTableRowDto> Rows { get; } = [];

    public ProtocolEditorViewModel(ProtocolDraftDto draft, IDocxGenerator docxGenerator, ICurrentUserService currentUserService)
    {
        _docxGenerator = docxGenerator;
        _currentUserService = currentUserService;
        _researchCardId = draft.ResearchCardId;

        DocumentNumber = draft.DocumentNumber;
        OrganizationName = draft.OrganizationName;
        DepartmentName = draft.DepartmentName;
        SamplingPlace = draft.SamplingPlace;
        SamplingDatesText = draft.SamplingDatesText;
        MethodsText = draft.MethodsText;
        ExaminedCount = draft.ExaminedCount;
        ClinicalSummary = draft.ClinicalSummary;
        Conclusion = draft.Conclusion;

        foreach (var row in draft.Rows)
            Rows.Add(row);

        RefreshPreview();
    }

    partial void OnDocumentNumberChanged(string value) => RefreshPreview();
    partial void OnOrganizationNameChanged(string value) => RefreshPreview();
    partial void OnDepartmentNameChanged(string value) => RefreshPreview();
    partial void OnSamplingPlaceChanged(string value) => RefreshPreview();
    partial void OnSamplingDatesTextChanged(string value) => RefreshPreview();
    partial void OnMethodsTextChanged(string value) => RefreshPreview();
    partial void OnExaminedCountChanged(int value) => RefreshPreview();
    partial void OnClinicalSummaryChanged(string value) => RefreshPreview();
    partial void OnConclusionChanged(string value) => RefreshPreview();

    public void RefreshPreview()
    {
        var sb = new StringBuilder();
        sb.AppendLine(OrganizationName.ToUpperInvariant());
        sb.AppendLine(DepartmentName);
        sb.AppendLine();
        sb.AppendLine($"ПРОТОКОЛ № {DocumentNumber} от {DateTime.Now:dd.MM.yyyy} г.");
        sb.AppendLine("ихтиопатологических исследований");
        sb.AppendLine(new string('-', 56));
        sb.AppendLine($"Место отбора материала: {SamplingPlace}");
        sb.AppendLine($"Дата отбора проб: {SamplingDatesText}");
        sb.AppendLine($"Методы исследования: {MethodsText}");
        sb.AppendLine($"Количество исследованных рыб: {ExaminedCount} экз.");
        if (!string.IsNullOrWhiteSpace(ClinicalSummary))
            sb.AppendLine($"\nКлинический анализ:\n{ClinicalSummary}");
        sb.AppendLine("\nТаблица 1 — Заражённость рыб:");
        foreach (var r in Rows)
            sb.AppendLine($"  • {r.FishSpecies} ({r.FishAge}) | {r.ParasiteName} | ЭИ: {r.Extensity} | ИИ: {r.Intensity} | АИ: {r.Amplitude}");
        if (!string.IsNullOrWhiteSpace(Conclusion))
            sb.AppendLine($"\nЗаключение:\n{Conclusion}");
        LivePreviewText = sb.ToString();
    }

    public async Task ExportDocxAsync(string outputPath)
    {
        var userId = _currentUserService.CurrentUser?.UserId ?? Guid.Empty;
        var draft = new ProtocolDraftDto
        {
            ResearchCardId = _researchCardId,
            DocumentNumber = DocumentNumber,
            DocumentDate = DateOnly.FromDateTime(DateTime.Now),
            OrganizationName = OrganizationName,
            DepartmentName = DepartmentName,
            SamplingPlace = SamplingPlace,
            SamplingDatesText = SamplingDatesText,
            MethodsText = MethodsText,
            ExaminedCount = ExaminedCount,
            ClinicalSummary = ClinicalSummary,
            Conclusion = Conclusion,
            Rows = [.. Rows]
        };

        var generated = await _docxGenerator.GenerateProtocolFromDraftAsync(draft, userId);
        await File.WriteAllBytesAsync(outputPath, generated.DocumentBinary);
    }
}
