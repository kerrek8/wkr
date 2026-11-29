using System.Collections.ObjectModel;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Services;

namespace VniroResearch.UI.ViewModels;

public partial class AnalyticsViewModel(SearchAndAnalyticsService analyticsService) : ObservableObject
{
    [ObservableProperty] private int _totalCards;
    [ObservableProperty] private int _totalSamples;

    public ObservableCollection<SummaryStatItem> ByStatus { get; } = [];
    public ObservableCollection<SummaryStatItem> ByBasin { get; } = [];
    public ObservableCollection<SummaryStatItem> TopFishSpecies { get; } = [];

    [RelayCommand]
    public async Task LoadAsync()
    {
        var stats = await analyticsService.GetSummaryStatsAsync(new SearchFilterDto());
        TotalCards = stats.TotalCards;
        TotalSamples = stats.TotalSamples;

        ByStatus.Clear();
        foreach (var x in stats.ByStatus) ByStatus.Add(x);

        ByBasin.Clear();
        foreach (var x in stats.ByBasin) ByBasin.Add(x);

        TopFishSpecies.Clear();
        foreach (var x in stats.TopFishSpecies) TopFishSpecies.Add(x);
    }
}
