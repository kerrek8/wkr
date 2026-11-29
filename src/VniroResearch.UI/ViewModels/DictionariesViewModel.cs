using System.Collections.ObjectModel;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;

namespace VniroResearch.UI.ViewModels;

public partial class DictionariesViewModel(DictionaryService dictionaryService) : ObservableObject
{
    [ObservableProperty] private string _newFishName = string.Empty;
    [ObservableProperty] private string _newParasiteName = string.Empty;

    public ObservableCollection<WaterBody> WaterBodies { get; } = [];
    public ObservableCollection<FishSpecies> FishSpeciesList { get; } = [];
    public ObservableCollection<Parasite> Parasites { get; } = [];

    [RelayCommand]
    public async Task LoadAsync()
    {
        WaterBodies.Clear();
        foreach (var item in await dictionaryService.GetWaterBodiesAsync(activeOnly: false))
            WaterBodies.Add(item);

        FishSpeciesList.Clear();
        foreach (var item in await dictionaryService.GetFishSpeciesAsync(activeOnly: false))
            FishSpeciesList.Add(item);

        Parasites.Clear();
        foreach (var item in await dictionaryService.GetParasitesAsync(activeOnly: false))
            Parasites.Add(item);
    }

    [RelayCommand]
    public async Task AddFishAsync()
    {
        if (string.IsNullOrWhiteSpace(NewFishName))
            return;
        await dictionaryService.AddFishSpeciesAsync(new FishSpecies { CommonName = NewFishName.Trim() });
        NewFishName = string.Empty;
        await LoadAsync();
    }

    [RelayCommand]
    public async Task AddParasiteAsync()
    {
        if (string.IsNullOrWhiteSpace(NewParasiteName))
            return;
        await dictionaryService.AddParasiteAsync(new Parasite { Name = NewParasiteName.Trim() });
        NewParasiteName = string.Empty;
        await LoadAsync();
    }
}
