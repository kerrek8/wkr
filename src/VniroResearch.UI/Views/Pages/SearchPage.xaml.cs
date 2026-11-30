using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using Microsoft.Win32;
using VniroResearch.UI.ViewModels;
using Wpf.Ui;

namespace VniroResearch.UI.Views.Pages;

public partial class SearchPage : Page
{
    private readonly SearchViewModel _viewModel;
    private readonly INavigationService _navigationService;

    public SearchPage(SearchViewModel viewModel, INavigationService navigationService)
    {
        _viewModel = viewModel;
        _navigationService = navigationService;
        DataContext = viewModel;
        InitializeComponent();
        Loaded += async (_, _) =>
        {
            try
            {
                await _viewModel.LoadFiltersAsync();
            }
            catch (Exception ex)
            {
                _viewModel.IsError = true;
                _viewModel.HasStatus = true;
                _viewModel.StatusMessage = $"Ошибка загрузки фильтров: {ex.Message}";
            }
        };
    }

    private void OpenCard_Click(object sender, RoutedEventArgs e)
    {
        if (_viewModel.PrepareOpenSelectedCard())
            _navigationService.Navigate(typeof(ResearchCardPage));
    }

    private void ResultsGrid_MouseDoubleClick(object sender, MouseButtonEventArgs e)
    {
        if (_viewModel.PrepareOpenSelectedCard())
            _navigationService.Navigate(typeof(ResearchCardPage));
    }

    private async void ExportExcel_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            var dialog = new SaveFileDialog
            {
                Filter = "Excel Workbook (*.xlsx)|*.xlsx",
                FileName = $"ВНИРО_Реестр_{DateTime.Now:yyyyMMdd}.xlsx"
            };
            if (dialog.ShowDialog() == true)
                await _viewModel.ExportToXlsxFileAsync(dialog.FileName);
        }
        catch (Exception ex)
        {
            _viewModel.IsError = true;
            _viewModel.HasStatus = true;
            _viewModel.StatusMessage = $"Ошибка выгрузки в Excel: {ex.Message}";
        }
    }
}
