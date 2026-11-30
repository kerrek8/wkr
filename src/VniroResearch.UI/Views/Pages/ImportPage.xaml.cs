using System.Windows;
using System.Windows.Controls;
using Microsoft.Win32;
using VniroResearch.UI.ViewModels;

namespace VniroResearch.UI.Views.Pages;

public partial class ImportPage : Page
{
    private readonly ImportViewModel _viewModel;

    public ImportPage(ImportViewModel viewModel)
    {
        _viewModel = viewModel;
        DataContext = viewModel;
        InitializeComponent();
    }

    private async void SelectFiles_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            var dialog = new OpenFileDialog
            {
                Filter = "Word Documents (*.docx)|*.docx",
                Multiselect = true
            };
            if (dialog.ShowDialog() == true)
                await _viewModel.ParseFilesAsync(dialog.FileNames);
        }
        catch (Exception ex)
        {
            _viewModel.IsError = true;
            _viewModel.HasStatus = true;
            _viewModel.StatusMessage = $"Ошибка выбора файлов: {ex.Message}";
        }
    }
}
