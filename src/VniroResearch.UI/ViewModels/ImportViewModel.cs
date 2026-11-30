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
    [ObservableProperty] private bool _hasStatus = true;
    [ObservableProperty] private bool _isError;
    [ObservableProperty] private bool _canCommit;

    public ObservableCollection<ImportedRowDto> PreviewRows { get; } = [];

    public async Task ParseFilesAsync(IEnumerable<string> paths)
    {
        try
        {
            _currentPreview = await importer.ParseFilesAsync(paths);
            PreviewRows.Clear();
            foreach (var row in _currentPreview.Rows)
                PreviewRows.Add(row);

            CanCommit = PreviewRows.Count > 0;
            IsError = _currentPreview.Rows.Count == 0 && _currentPreview.Warnings.Count > 0;
            HasStatus = true;
            StatusMessage = PreviewRows.Count > 0
                ? $"Распознано строк: {PreviewRows.Count}. Предупреждений: {_currentPreview.Warnings.Count}."
                : "Не удалось распознать таблицы «Приложение А» в выбранных файлах.";
        }
        catch (Exception ex)
        {
            CanCommit = false;
            IsError = true;
            HasStatus = true;
            StatusMessage = $"Ошибка чтения файлов: {ex.Message}";
        }
    }

    [RelayCommand]
    public async Task CommitAsync()
    {
        if (_currentPreview is null || currentUserService.CurrentUser is null)
            return;

        try
        {
            var rTypes = await dictionaryService.GetResearchTypesAsync();
            var defaultType = rTypes.FirstOrDefault()?.Id ?? Guid.Empty;
            if (defaultType == Guid.Empty)
            {
                IsError = true;
                HasStatus = true;
                StatusMessage = "В справочнике отсутствует хотя бы один тип исследования.";
                return;
            }

            var res = await importer.CommitImportAsync(
                _currentPreview,
                currentUserService.CurrentUser.UserId,
                defaultType);

            CanCommit = false;
            IsError = false;
            HasStatus = true;
            StatusMessage = $"Успешно импортировано карточек в БД: {res.ImportedCardsCount}.";
        }
        catch (Exception ex)
        {
            IsError = true;
            HasStatus = true;
            StatusMessage = $"Ошибка загрузки в БД: {ex.Message}";
        }
    }
}
