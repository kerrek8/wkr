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

public record StatusFilterOption(ResearchStatus? Value, string DisplayName);

public partial class SearchViewModel(
    SearchAndAnalyticsService searchService,
    DictionaryService dictionaryService,
    IExcelExportService excelExportService,
    ISelectedCardContext? selectedCardContext = null,
    ICurrentUserService? currentUserService = null) : ObservableObject
{
    private CancellationTokenSource? _debounceCts;
    private bool _suppressAutoSearch;

    [ObservableProperty] private string? _queryText;
    [ObservableProperty] private string? _catchYearText;
    [ObservableProperty] private WaterBody? _selectedWaterBody;
    [ObservableProperty] private FishSpecies? _selectedFishSpecies;
    [ObservableProperty] private StatusFilterOption? _selectedStatusOption;
    [ObservableProperty] private ResearchSearchItemDto? _selectedItem;
    [ObservableProperty] private string _statusMessage = string.Empty;
    [ObservableProperty] private bool _hasStatus;
    [ObservableProperty] private bool _isError;
    [ObservableProperty] private bool _isBusy;

    public bool IsEmpty => Results.Count == 0;
    public bool IsHeadOfLab => currentUserService?.CurrentUser?.Role is UserRoleCode.HeadOfLab or UserRoleCode.Admin;

    public ObservableCollection<ResearchSearchItemDto> Results { get; } = [];
    public ObservableCollection<WaterBody> WaterBodies { get; } = [];
    public ObservableCollection<FishSpecies> FishSpeciesList { get; } = [];
    public IReadOnlyList<StatusFilterOption> StatusOptions { get; } =
    [
        new(null, "(Все статусы)"),
        new(ResearchStatus.Draft, "Черновик"),
        new(ResearchStatus.InReview, "На проверке"),
        new(ResearchStatus.Approved, "Утверждено"),
        new(ResearchStatus.Archived, "Архив")
    ];

    partial void OnQueryTextChanged(string? value) => TriggerDebouncedSearch();
    partial void OnCatchYearTextChanged(string? value) => TriggerDebouncedSearch();
    partial void OnSelectedWaterBodyChanged(WaterBody? value) => TriggerImmediateSearch();
    partial void OnSelectedFishSpeciesChanged(FishSpecies? value) => TriggerImmediateSearch();
    partial void OnSelectedStatusOptionChanged(StatusFilterOption? value) => TriggerImmediateSearch();

    private void TriggerImmediateSearch()
    {
        if (!_suppressAutoSearch)
            _ = SearchAsync();
    }

    private void TriggerDebouncedSearch()
    {
        if (_suppressAutoSearch)
            return;

        _debounceCts?.Cancel();
        _debounceCts = new CancellationTokenSource();
        var token = _debounceCts.Token;

        _ = Task.Run(async () =>
        {
            try
            {
                await Task.Delay(250, token);
                if (!token.IsCancellationRequested)
                    await SearchAsync();
            }
            catch (TaskCanceledException) { }
        }, token);
    }

    [RelayCommand]
    public async Task LoadFiltersAsync()
    {
        _suppressAutoSearch = true;
        try
        {
            WaterBodies.Clear();
            WaterBodies.Add(new WaterBody { Id = Guid.Empty, Name = "(Все водоёмы)" });
            foreach (var wb in await dictionaryService.GetWaterBodiesAsync())
                WaterBodies.Add(wb);
            SelectedWaterBody = WaterBodies[0];

            FishSpeciesList.Clear();
            FishSpeciesList.Add(new FishSpecies { Id = Guid.Empty, CommonName = "(Все виды)" });
            foreach (var f in await dictionaryService.GetFishSpeciesAsync())
                FishSpeciesList.Add(f);
            SelectedFishSpecies = FishSpeciesList[0];

            SelectedStatusOption = StatusOptions[0];
        }
        finally
        {
            _suppressAutoSearch = false;
        }

        await SearchAsync();
    }

    [RelayCommand]
    public async Task SearchAsync()
    {
        IsBusy = true;
        try
        {
            var items = await searchService.SearchAsync(new SearchFilterDto
            {
                QueryText = QueryText,
                CatchYearText = CatchYearText,
                WaterBodyId = SelectedWaterBody is { Id: var wbId } && wbId != Guid.Empty ? wbId : null,
                FishSpeciesId = SelectedFishSpecies is { Id: var fsId } && fsId != Guid.Empty ? fsId : null,
                Status = SelectedStatusOption?.Value
            });

            void Apply()
            {
                Results.Clear();
                foreach (var item in items)
                    Results.Add(item);

                IsError = false;
                HasStatus = true;
                StatusMessage = $"Найдено записей: {Results.Count}";
                OnPropertyChanged(nameof(IsEmpty));
            }

            if (System.Windows.Application.Current?.Dispatcher is { } dispatcher && !dispatcher.CheckAccess())
                dispatcher.Invoke(Apply);
            else
                Apply();
        }
        catch (Exception ex)
        {
            IsError = true;
            HasStatus = true;
            StatusMessage = $"Ошибка поиска: {ex.Message}";
        }
        finally
        {
            IsBusy = false;
        }
    }

    [RelayCommand]
    private void FilterPendingReview()
    {
        SelectedStatusOption = StatusOptions.FirstOrDefault(s => s.Value == ResearchStatus.InReview);
    }

    [RelayCommand]
    public async Task ResetFiltersAsync()
    {
        _suppressAutoSearch = true;
        try
        {
            QueryText = null;
            CatchYearText = null;
            SelectedWaterBody = WaterBodies.FirstOrDefault();
            SelectedFishSpecies = FishSpeciesList.FirstOrDefault();
            SelectedStatusOption = StatusOptions[0];
        }
        finally
        {
            _suppressAutoSearch = false;
        }

        await SearchAsync();
    }

    public bool PrepareOpenSelectedCard()
    {
        if (SelectedItem is null || selectedCardContext is null)
            return false;

        selectedCardContext.SelectedCardId = SelectedItem.Id;
        return true;
    }

    public async Task ExportToXlsxFileAsync(string path)
    {
        try
        {
            var bytes = await excelExportService.ExportToXlsxAsync(Results);
            await File.WriteAllBytesAsync(path, bytes);
            IsError = false;
            HasStatus = true;
            StatusMessage = $"Успешно выгружено в Excel: {Path.GetFileName(path)}";
        }
        catch (Exception ex)
        {
            IsError = true;
            HasStatus = true;
            StatusMessage = $"Ошибка экспорта в Excel: {ex.Message}";
        }
    }
}
