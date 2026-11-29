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

public partial class SearchViewModel(
    SearchAndAnalyticsService searchService,
    DictionaryService dictionaryService,
    IExcelExportService excelExportService) : ObservableObject
{
    [ObservableProperty] private string? _queryText;
    [ObservableProperty] private int? _catchYear;
    [ObservableProperty] private WaterBody? _selectedWaterBody;
    [ObservableProperty] private FishSpecies? _selectedFishSpecies;
    [ObservableProperty] private ResearchStatus? _selectedStatus;
    [ObservableProperty] private string _statusMessage = string.Empty;
    [ObservableProperty] private bool _isBusy;

    public ObservableCollection<ResearchSearchItemDto> Results { get; } = [];
    public ObservableCollection<WaterBody> WaterBodies { get; } = [];
    public ObservableCollection<FishSpecies> FishSpeciesList { get; } = [];
    public IReadOnlyList<ResearchStatus> Statuses { get; } = Enum.GetValues<ResearchStatus>();

    [RelayCommand]
    public async Task LoadFiltersAsync()
    {
        WaterBodies.Clear();
        foreach (var wb in await dictionaryService.GetWaterBodiesAsync())
            WaterBodies.Add(wb);

        FishSpeciesList.Clear();
        foreach (var f in await dictionaryService.GetFishSpeciesAsync())
            FishSpeciesList.Add(f);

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
                CatchYear = CatchYear,
                WaterBodyId = SelectedWaterBody?.Id,
                FishSpeciesId = SelectedFishSpecies?.Id,
                Status = SelectedStatus
            });

            Results.Clear();
            foreach (var item in items)
                Results.Add(item);

            StatusMessage = $"Найдено записей: {Results.Count}";
        }
        finally
        {
            IsBusy = false;
        }
    }

    [RelayCommand]
    public void ResetFilters()
    {
        QueryText = null;
        CatchYear = null;
        SelectedWaterBody = null;
        SelectedFishSpecies = null;
        SelectedStatus = null;
    }

    public async Task ExportToXlsxFileAsync(string path)
    {
        var bytes = await excelExportService.ExportToXlsxAsync(Results);
        await File.WriteAllBytesAsync(path, bytes);
        StatusMessage = $"Выгружено в Excel: {Path.GetFileName(path)}";
    }
}
