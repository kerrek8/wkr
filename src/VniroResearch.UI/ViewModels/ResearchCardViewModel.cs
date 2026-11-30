using System.Collections.ObjectModel;
using System.IO;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.UI.ViewModels;

public partial class ResearchCardViewModel(
    ResearchCardService cardService,
    DictionaryService dictionaryService,
    AttachmentService attachmentService,
    IDocxGenerator docxGenerator,
    ICurrentUserService currentUserService,
    ISelectedCardContext? selectedCardContext = null) : ObservableObject
{
    [ObservableProperty]
    [NotifyPropertyChangedFor(nameof(IsCardSaved))]
    [NotifyPropertyChangedFor(nameof(IsNotSaved))]
    [NotifyPropertyChangedFor(nameof(CanSubmitForReview))]
    [NotifyPropertyChangedFor(nameof(CanApproveOrReturn))]
    private Guid? _cardId;

    [ObservableProperty]
    [NotifyPropertyChangedFor(nameof(StatusDisplay))]
    [NotifyPropertyChangedFor(nameof(CanSubmitForReview))]
    [NotifyPropertyChangedFor(nameof(CanApproveOrReturn))]
    private ResearchStatus _currentStatus = ResearchStatus.Draft;

    [ObservableProperty] private string _title = string.Empty;
    [ObservableProperty] private ResearchType? _selectedResearchType;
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
    [ObservableProperty] private string _reviewCommentInput = string.Empty;
    [ObservableProperty] private string _feedbackMessage = string.Empty;
    [ObservableProperty] private bool _hasFeedback;
    [ObservableProperty] private bool _isFeedbackError;

    public bool IsCardSaved => CardId.HasValue;
    public bool IsNotSaved => !CardId.HasValue;
    public bool CanSubmitForReview => IsCardSaved && CurrentStatus == ResearchStatus.Draft;
    public bool CanApproveOrReturn => IsCardSaved
                                      && CurrentStatus == ResearchStatus.InReview
                                      && currentUserService.CurrentUser?.Role is UserRoleCode.HeadOfLab or UserRoleCode.Admin;

    public string StatusDisplay => CurrentStatus switch
    {
        ResearchStatus.Draft => "Черновик",
        ResearchStatus.InReview => "На проверке",
        ResearchStatus.Approved => "Утверждено",
        ResearchStatus.Archived => "Архив",
        _ => CurrentStatus.ToString()
    };

    public ObservableCollection<ResearchType> ResearchTypes { get; } = [];
    public ObservableCollection<WaterBody> WaterBodies { get; } = [];
    public ObservableCollection<FishSpecies> FishSpeciesList { get; } = [];
    public ObservableCollection<Parasite> Parasites { get; } = [];
    public ObservableCollection<Attachment> Attachments { get; } = [];

    [RelayCommand]
    public async Task LoadDictionariesAsync()
    {
        ResearchTypes.Clear();
        foreach (var item in await dictionaryService.GetResearchTypesAsync()) ResearchTypes.Add(item);
        SelectedResearchType ??= ResearchTypes.FirstOrDefault();

        WaterBodies.Clear();
        foreach (var item in await dictionaryService.GetWaterBodiesAsync()) WaterBodies.Add(item);
        SelectedWaterBody ??= WaterBodies.FirstOrDefault();

        FishSpeciesList.Clear();
        foreach (var item in await dictionaryService.GetFishSpeciesAsync()) FishSpeciesList.Add(item);
        SelectedFishSpecies ??= FishSpeciesList.FirstOrDefault();

        Parasites.Clear();
        foreach (var item in await dictionaryService.GetParasitesAsync()) Parasites.Add(item);
        SelectedParasite ??= Parasites.FirstOrDefault();

        if (selectedCardContext?.SelectedCardId is { } loadId)
        {
            selectedCardContext.SelectedCardId = null;
            await LoadCardByIdAsync(loadId);
        }
    }

    public async Task LoadCardByIdAsync(Guid id)
    {
        var card = await cardService.GetByIdAsync(id);
        if (card is null)
        {
            SetFeedback("Карточка не найдена.", true);
            return;
        }

        CardId = card.Id;
        CurrentStatus = card.Status;
        Title = card.Title;
        SelectedResearchType = ResearchTypes.FirstOrDefault(r => r.Id == card.ResearchTypeId) ?? SelectedResearchType;
        SelectedWaterBody = WaterBodies.FirstOrDefault(w => w.Id == card.WaterBodyId) ?? SelectedWaterBody;
        CatchPeriodText = card.CatchPeriodText;
        CatchDateStart = card.CatchDateStart?.ToDateTime(TimeOnly.MinValue);
        CatchDateEnd = card.CatchDateEnd?.ToDateTime(TimeOnly.MinValue);
        ClinicalSummary = card.ClinicalSummary;
        Conclusion = card.Conclusion;
        ReviewCommentInput = card.ReviewComment ?? string.Empty;

        var firstSample = card.FishSamples.FirstOrDefault();
        if (firstSample is not null)
        {
            SelectedFishSpecies = FishSpeciesList.FirstOrDefault(f => f.Id == firstSample.FishSpeciesId) ?? SelectedFishSpecies;
            ExaminedCount = firstSample.ExaminedCount;
            var firstFinding = firstSample.ParasitologyFindings.FirstOrDefault();
            if (firstFinding is not null)
            {
                SelectedParasite = Parasites.FirstOrDefault(p => p.Id == firstFinding.ParasiteId) ?? SelectedParasite;
                ExtensityPercent = firstFinding.ExtensityPercent;
                IntensityMean = firstFinding.IntensityMean;
            }
        }

        Attachments.Clear();
        foreach (var att in card.Attachments)
            Attachments.Add(att);

        SetFeedback($"Открыта карточка «{card.Title}» (Статус: {StatusDisplay}).", false);
    }

    [RelayCommand]
    public void NewCard()
    {
        CardId = null;
        CurrentStatus = ResearchStatus.Draft;
        Title = string.Empty;
        CatchPeriodText = null;
        CatchDateStart = null;
        CatchDateEnd = null;
        ClinicalSummary = null;
        Conclusion = null;
        ReviewCommentInput = string.Empty;
        Attachments.Clear();
        HasFeedback = false;
    }

    [RelayCommand]
    public async Task SaveDraftAsync()
    {
        if (SelectedResearchType is null || SelectedWaterBody is null)
        {
            SetFeedback("Выберите тип исследования и водоём.", true);
            return;
        }

        try
        {
            var catchStart = CatchDateStart.HasValue ? DateOnly.FromDateTime(CatchDateStart.Value) : (DateOnly?)null;
            var catchEnd = CatchDateEnd.HasValue ? DateOnly.FromDateTime(CatchDateEnd.Value) : (DateOnly?)null;

            if (!CardId.HasValue)
            {
                var dupes = await cardService.FindPotentialDuplicatesAsync(Title, SelectedWaterBody.Id, catchStart, catchEnd);
                if (dupes.Count > 0)
                {
                    SetFeedback($"Предупреждение: найдено похожих карточек ({dupes.Count}). Проверьте дубликаты.", true);
                    return;
                }
            }

            var dto = new SaveResearchCardDto
            {
                Id = CardId,
                Title = Title,
                ResearchTypeId = SelectedResearchType.Id,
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
                SetFeedback(result.Error ?? "Ошибка сохранения.", true);
                return;
            }

            CardId = result.Value!.Id;
            CurrentStatus = result.Value.Status;
            SetFeedback($"Черновик сохранён (ID: {CardId:N}). Теперь можно прикреплять файлы, открывать редактор протокола или отправить на проверку.", false);
        }
        catch (Exception ex)
        {
            SetFeedback($"Ошибка сохранения: {ex.Message}", true);
        }
    }

    [RelayCommand]
    public async Task SubmitForReviewAsync()
    {
        if (!CardId.HasValue)
        {
            SetFeedback("Сначала сохраните черновик.", true);
            return;
        }

        var result = await cardService.SubmitForReviewAsync(CardId.Value);
        if (result.IsSuccess)
        {
            CurrentStatus = result.Value!.Status;
            SetFeedback("Карточка отправлена на проверку заведующему.", false);
        }
        else
        {
            SetFeedback(result.Error ?? "Ошибка отправки на проверку.", true);
        }
    }

    [RelayCommand]
    public async Task ApproveAsync()
    {
        if (!CardId.HasValue) return;
        var result = await cardService.ApproveAsync(CardId.Value);
        if (result.IsSuccess)
        {
            CurrentStatus = result.Value!.Status;
            SetFeedback("Карточка утверждена.", false);
        }
        else
        {
            SetFeedback(result.Error ?? "Ошибка утверждения.", true);
        }
    }

    [RelayCommand]
    public async Task ReturnForRevisionAsync()
    {
        if (!CardId.HasValue) return;
        var result = await cardService.ReturnForRevisionAsync(CardId.Value, ReviewCommentInput);
        if (result.IsSuccess)
        {
            CurrentStatus = result.Value!.Status;
            SetFeedback("Карточка возвращена на доработку с сохранением введённых данных.", false);
        }
        else
        {
            SetFeedback(result.Error ?? "Ошибка возврата на доработку.", true);
        }
    }

    public async Task<ProtocolEditorViewModel?> CreateProtocolEditorViewModelAsync()
    {
        if (!CardId.HasValue)
        {
            SetFeedback("Сначала сохраните карточку.", true);
            return null;
        }

        var draft = await docxGenerator.BuildProtocolDraftAsync(CardId.Value, $"П-{DateTime.Now:yyyyMMdd-HHmm}");
        return new ProtocolEditorViewModel(draft, docxGenerator, currentUserService);
    }

    public async Task AttachFileAsync(string filePath)
    {
        if (!CardId.HasValue)
        {
            SetFeedback("Сначала сохраните карточку.", true);
            return;
        }

        try
        {
            var bytes = await File.ReadAllBytesAsync(filePath);
            var res = await attachmentService.UploadAsync(CardId.Value, Path.GetFileName(filePath), "application/octet-stream", bytes);
            if (res.IsSuccess)
            {
                Attachments.Add(res.Value!);
                SetFeedback($"Файл успешно прикреплён в БД: {res.Value!.FileName}", false);
            }
            else
            {
                SetFeedback(res.Error ?? "Ошибка загрузки.", true);
            }
        }
        catch (Exception ex)
        {
            SetFeedback($"Ошибка загрузки файла: {ex.Message}", true);
        }
    }

    private void SetFeedback(string message, bool isError)
    {
        FeedbackMessage = message;
        IsFeedbackError = isError;
        HasFeedback = true;
    }
}
