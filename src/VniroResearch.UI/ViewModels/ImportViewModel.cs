using System.Collections.ObjectModel;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;
using VniroResearch.Application.Services;

namespace VniroResearch.UI.ViewModels;

public partial class ImportViewModel(
    IDocxBatchImporter importer,
    DictionaryService dictionaryService,
    ICurrentUserService currentUserService) : ObservableObject
{
    private ImportBatchPreview? _currentPreview;

    [ObservableProperty] private string _statusMessage = "Выберите файлы отчётов Word («Приложение А») для предпросмотра.";
    [ObservableProperty] private bool _canCommit;

    public ObservableCollection<ImportedRowDto> PreviewRows { get; } = [];

    public async Task ParseFilesAsync(IEnumerable<string> paths)
    {
        _currentPreview = await importer.ParseFilesAsync(paths);
        PreviewRows.Clear();
        foreach (var row in _currentPreview.Rows)
            PreviewRows.Add(row);

        CanCommit = PreviewRows.Count > 0;
        StatusMessage = $"Распознано строк: {PreviewRows.Count}. Предупреждений: {_currentPreview.Warnings.Count}.";
    }

    [RelayCommand]
    public async Task CommitAsync()
    {
        if (_currentPreview is null || currentUserService.CurrentUser is null)
            return;

        var rTypes = await dictionaryService.GetResearchTypesAsync();
        var defaultType = rTypes.FirstOrDefault()?.Id ?? Guid.Empty;
        if (defaultType == Guid.Empty)
        {
            StatusMessage = "В справочнике отсутствует хотя бы один тип исследования.";
            return;
        }

        var res = await importer.CommitImportAsync(
            _currentPreview,
            currentUserService.CurrentUser.UserId,
            currentUserService.CurrentUser.DepartmentId,
            defaultType);

        CanCommit = false;
        StatusMessage = $"Импортировано карточек: {res.ImportedCardsCount}.";
    }
}
