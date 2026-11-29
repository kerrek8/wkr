using System.Collections.ObjectModel;
using System.IO;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;

namespace VniroResearch.UI.ViewModels;

public partial class ResearchCardViewModel(
    ResearchCardService cardService,
    DictionaryService dictionaryService,
    AttachmentService attachmentService,
    IDocxGenerator docxGenerator,
    ICurrentUserService currentUserService) : ObservableObject
{
    [ObservableProperty] private Guid? _cardId;
    [ObservableProperty] private string _title = string.Empty;
    [ObservableProperty] private ResearchType? _selectedResearchType;
    [ObservableProperty] private Department? _selectedDepartment;
    [ObservableProperty] private WaterBody? _selectedWaterBody;
    [ObservableProperty] private string? _catchPeriodText;
    [ObservableProperty] private DateTime? _catchDateStart;
    [ObservableProperty] private DateTime? _catchDateEnd;
    [ObservableProperty] private FishSpecies? _selectedFishSpecies;
    [ObservableProperty] private int _examinedCount = 10;
    [ObservableProperty] private Parasite? _selectedParasite;
    [ObservableProperty] private decimal? _extensityPercent;
    [ObservableProperty] private decimal? _intensityMean;
    [ObservableProperty] private string? _clinicalSummary;
    [ObservableProperty] private string? _conclusion;
    [ObservableProperty] private string _feedbackMessage = string.Empty;

    public ObservableCollection<ResearchType> ResearchTypes { get; } = [];
    public ObservableCollection<Department> Departments { get; } = [];
    public ObservableCollection<WaterBody> WaterBodies { get; } = [];
    public ObservableCollection<FishSpecies> FishSpeciesList { get; } = [];
    public ObservableCollection<Parasite> Parasites { get; } = [];

    [RelayCommand]
    public async Task LoadDictionariesAsync()
    {
        ResearchTypes.Clear();
        foreach (var item in await dictionaryService.GetResearchTypesAsync()) ResearchTypes.Add(item);
        SelectedResearchType ??= ResearchTypes.FirstOrDefault();

        Departments.Clear();
        foreach (var item in await dictionaryService.GetDepartmentsAsync()) Departments.Add(item);
        SelectedDepartment ??= Departments.FirstOrDefault();

        WaterBodies.Clear();
        foreach (var item in await dictionaryService.GetWaterBodiesAsync()) WaterBodies.Add(item);
        SelectedWaterBody ??= WaterBodies.FirstOrDefault();

        FishSpeciesList.Clear();
        foreach (var item in await dictionaryService.GetFishSpeciesAsync()) FishSpeciesList.Add(item);
        SelectedFishSpecies ??= FishSpeciesList.FirstOrDefault();

        Parasites.Clear();
        foreach (var item in await dictionaryService.GetParasitesAsync()) Parasites.Add(item);
        SelectedParasite ??= Parasites.FirstOrDefault();
    }

    [RelayCommand]
    public async Task SaveDraftAsync()
    {
        if (SelectedResearchType is null || SelectedDepartment is null || SelectedWaterBody is null)
        {
            FeedbackMessage = "Выберите тип исследования, подразделение и водоём.";
            return;
        }

        var catchStart = CatchDateStart.HasValue ? DateOnly.FromDateTime(CatchDateStart.Value) : (DateOnly?)null;
        var catchEnd = CatchDateEnd.HasValue ? DateOnly.FromDateTime(CatchDateEnd.Value) : (DateOnly?)null;

        if (!CardId.HasValue)
        {
            var dupes = await cardService.FindPotentialDuplicatesAsync(Title, SelectedWaterBody.Id, catchStart, catchEnd);
            if (dupes.Count > 0)
            {
                FeedbackMessage = $"Предупреждение: найдено похожих карточек ({dupes.Count}). Проверьте дубликаты.";
            }
        }

        var dto = new SaveResearchCardDto
        {
            Id = CardId,
            Title = Title,
            ResearchTypeId = SelectedResearchType.Id,
            DepartmentId = SelectedDepartment.Id,
            WaterBodyId = SelectedWaterBody.Id,
            CatchPeriodText = CatchPeriodText,
            CatchDateStart = catchStart,
            CatchDateEnd = catchEnd,
            ClinicalSummary = ClinicalSummary,
            Conclusion = Conclusion
        };

        if (SelectedFishSpecies is not null)
        {
            var sample = new FishSampleDto
            {
                FishSpeciesId = SelectedFishSpecies.Id,
                ExaminedCount = ExaminedCount
            };
            if (SelectedParasite is not null)
            {
                sample.Findings.Add(new ParasitologyFindingDto
                {
                    ParasiteId = SelectedParasite.Id,
                    ExtensityPercent = ExtensityPercent,
                    IntensityMean = IntensityMean
                });
            }
            dto.FishSamples.Add(sample);
        }

        var result = await cardService.SaveDraftAsync(dto);
        if (!result.IsSuccess)
        {
            FeedbackMessage = result.Error ?? "Ошибка сохранения.";
            return;
        }

        CardId = result.Value!.Id;
        FeedbackMessage = $"Черновик сохранён (ID: {CardId:N})";
    }

    [RelayCommand]
    public async Task SubmitForReviewAsync()
    {
        if (!CardId.HasValue)
        {
            FeedbackMessage = "Сначала сохраните черновик.";
            return;
        }

        var result = await cardService.SubmitForReviewAsync(CardId.Value);
        FeedbackMessage = result.IsSuccess ? "Карточка отправлена на проверку заведующему." : (result.Error ?? "Ошибка.");
    }

    public async Task GenerateProtocolToFileAsync(string path)
    {
        if (!CardId.HasValue || currentUserService.CurrentUser is null)
        {
            FeedbackMessage = "Сначала сохраните карточку.";
            return;
        }

        var doc = await docxGenerator.GenerateProtocolAsync(CardId.Value, currentUserService.CurrentUser.UserId, $"П-{DateTime.Now:yyyyMMdd-HHmm}");
        await File.WriteAllBytesAsync(path, doc.DocumentBinary);
        FeedbackMessage = $"Протокол сохранён: {Path.GetFileName(path)}";
    }

    public async Task AttachFileAsync(string filePath)
    {
        if (!CardId.HasValue)
        {
            FeedbackMessage = "Сначала сохраните карточку.";
            return;
        }

        var bytes = await File.ReadAllBytesAsync(filePath);
        var res = await attachmentService.UploadAsync(CardId.Value, Path.GetFileName(filePath), "application/octet-stream", bytes);
        FeedbackMessage = res.IsSuccess ? $"Файл прикреплён: {res.Value!.FileName}" : (res.Error ?? "Ошибка загрузки.");
    }
}
