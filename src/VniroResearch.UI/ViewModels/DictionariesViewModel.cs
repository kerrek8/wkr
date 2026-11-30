using System.Collections.ObjectModel;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;

namespace VniroResearch.UI.ViewModels;

public partial class DictionariesViewModel(DictionaryService dictionaryService) : ObservableObject
{
    [ObservableProperty] private string _newFishName = string.Empty;
    [ObservableProperty] private string _newFishLatin = string.Empty;
    [ObservableProperty] private string _newFishEcoGroup = "Нехищная";
    [ObservableProperty] private FishSpecies? _selectedFish;

    [ObservableProperty] private string _newParasiteName = string.Empty;
    [ObservableProperty] private string _newParasiteGroup = string.Empty;
    [ObservableProperty] private Parasite? _selectedParasite;

    [ObservableProperty] private string _newWaterBodyName = string.Empty;
    [ObservableProperty] private string _newWaterBodyDistrict = string.Empty;
    [ObservableProperty] private string? _newWaterBodyZone;
    [ObservableProperty] private WaterBody? _selectedWaterBody;

    [ObservableProperty] private string _statusMessage = string.Empty;
    [ObservableProperty] private bool _hasStatus;
    [ObservableProperty] private bool _isError;

    public ObservableCollection<WaterBody> WaterBodies { get; } = [];
    public ObservableCollection<FishSpecies> FishSpeciesList { get; } = [];
    public ObservableCollection<Parasite> Parasites { get; } = [];

    partial void OnSelectedFishChanged(FishSpecies? value)
    {
        if (value is null) return;
        NewFishName = value.CommonName;
        NewFishLatin = value.LatinName ?? string.Empty;
        NewFishEcoGroup = value.EcologicalGroup;
    }

    partial void OnSelectedParasiteChanged(Parasite? value)
    {
        if (value is null) return;
        NewParasiteName = value.Name;
        NewParasiteGroup = value.GroupName ?? string.Empty;
    }

    partial void OnSelectedWaterBodyChanged(WaterBody? value)
    {
        if (value is null) return;
        NewWaterBodyName = value.Name;
        NewWaterBodyDistrict = value.District;
        NewWaterBodyZone = value.ZoneNumber;
    }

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
        {
            SetStatus("Введите название вида рыбы.", true);
            return;
        }
        await dictionaryService.AddFishSpeciesAsync(new FishSpecies
        {
            CommonName = NewFishName.Trim(),
            LatinName = string.IsNullOrWhiteSpace(NewFishLatin) ? null : NewFishLatin.Trim(),
            EcologicalGroup = NewFishEcoGroup
        });
        NewFishName = string.Empty;
        NewFishLatin = string.Empty;
        await LoadAsync();
        SetStatus("Вид рыбы добавлен.", false);
    }

    [RelayCommand]
    public async Task UpdateFishAsync()
    {
        if (SelectedFish is null || string.IsNullOrWhiteSpace(NewFishName))
        {
            SetStatus("Выберите вид рыбы из списка и заполните название.", true);
            return;
        }
        SelectedFish.CommonName = NewFishName.Trim();
        SelectedFish.LatinName = string.IsNullOrWhiteSpace(NewFishLatin) ? null : NewFishLatin.Trim();
        SelectedFish.EcologicalGroup = NewFishEcoGroup;
        await dictionaryService.UpdateFishSpeciesAsync(SelectedFish);
        await LoadAsync();
        SetStatus("Изменения вида рыбы сохранены.", false);
    }

    [RelayCommand]
    public async Task DeleteFishAsync()
    {
        if (SelectedFish is null || !ConfirmDelete($"Удалить вид рыбы «{SelectedFish.CommonName}»?")) return;
        await dictionaryService.DeleteFishSpeciesAsync(SelectedFish);
        SelectedFish = null;
        NewFishName = string.Empty;
        await LoadAsync();
        SetStatus("Вид рыбы удалён.", false);
    }

    [RelayCommand]
    public async Task AddParasiteAsync()
    {
        if (string.IsNullOrWhiteSpace(NewParasiteName))
        {
            SetStatus("Введите наименование паразита.", true);
            return;
        }
        await dictionaryService.AddParasiteAsync(new Parasite
        {
            Name = NewParasiteName.Trim(),
            GroupName = string.IsNullOrWhiteSpace(NewParasiteGroup) ? null : NewParasiteGroup.Trim()
        });
        NewParasiteName = string.Empty;
        NewParasiteGroup = string.Empty;
        await LoadAsync();
        SetStatus("Паразит добавлен.", false);
    }

    [RelayCommand]
    public async Task UpdateParasiteAsync()
    {
        if (SelectedParasite is null || string.IsNullOrWhiteSpace(NewParasiteName))
        {
            SetStatus("Выберите паразита из списка.", true);
            return;
        }
        SelectedParasite.Name = NewParasiteName.Trim();
        SelectedParasite.GroupName = string.IsNullOrWhiteSpace(NewParasiteGroup) ? null : NewParasiteGroup.Trim();
        await dictionaryService.UpdateParasiteAsync(SelectedParasite);
        await LoadAsync();
        SetStatus("Изменения сохранены.", false);
    }

    [RelayCommand]
    public async Task DeleteParasiteAsync()
    {
        if (SelectedParasite is null || !ConfirmDelete($"Удалить паразита «{SelectedParasite.Name}»?")) return;
        await dictionaryService.DeleteParasiteAsync(SelectedParasite);
        SelectedParasite = null;
        NewParasiteName = string.Empty;
        await LoadAsync();
        SetStatus("Запись удалена.", false);
    }

    [RelayCommand]
    public async Task AddWaterBodyAsync()
    {
        if (string.IsNullOrWhiteSpace(NewWaterBodyName))
        {
            SetStatus("Введите название водоёма.", true);
            return;
        }
        var basins = await dictionaryService.GetWaterBasinsAsync();
        var basin = basins.FirstOrDefault();
        if (basin is null)
        {
            SetStatus("В базе отсутствует водный бассейн.", true);
            return;
        }
        await dictionaryService.AddWaterBodyAsync(new WaterBody
        {
            BasinId = basin.Id,
            Name = NewWaterBodyName.Trim(),
            District = NewWaterBodyDistrict.Trim(),
            ZoneNumber = string.IsNullOrWhiteSpace(NewWaterBodyZone) ? null : NewWaterBodyZone.Trim()
        });
        NewWaterBodyName = string.Empty;
        NewWaterBodyDistrict = string.Empty;
        NewWaterBodyZone = null;
        await LoadAsync();
        SetStatus("Водоём добавлен.", false);
    }

    [RelayCommand]
    public async Task UpdateWaterBodyAsync()
    {
        if (SelectedWaterBody is null || string.IsNullOrWhiteSpace(NewWaterBodyName))
        {
            SetStatus("Выберите водоём из списка.", true);
            return;
        }
        SelectedWaterBody.Name = NewWaterBodyName.Trim();
        SelectedWaterBody.District = NewWaterBodyDistrict.Trim();
        SelectedWaterBody.ZoneNumber = string.IsNullOrWhiteSpace(NewWaterBodyZone) ? null : NewWaterBodyZone.Trim();
        await dictionaryService.UpdateWaterBodyAsync(SelectedWaterBody);
        await LoadAsync();
        SetStatus("Изменения водоёма сохранены.", false);
    }

    [RelayCommand]
    public async Task DeleteWaterBodyAsync()
    {
        if (SelectedWaterBody is null || !ConfirmDelete($"Удалить водоём «{SelectedWaterBody.Name}»?")) return;
        await dictionaryService.DeleteWaterBodyAsync(SelectedWaterBody);
        SelectedWaterBody = null;
        NewWaterBodyName = string.Empty;
        await LoadAsync();
        SetStatus("Водоём удалён.", false);
    }

    private static bool ConfirmDelete(string message)
    {
        if (System.Windows.Application.Current?.MainWindow is not { } owner)
            return true;

        return System.Windows.MessageBox.Show(
            owner,
            message,
            "Подтверждение удаления",
            System.Windows.MessageBoxButton.YesNo,
            System.Windows.MessageBoxImage.Question) == System.Windows.MessageBoxResult.Yes;
    }

    private void SetStatus(string msg, bool isError)
    {
        StatusMessage = msg;
        IsError = isError;
        HasStatus = true;
    }
}
