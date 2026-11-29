using System.Windows;
using System.Windows.Controls;
using Microsoft.Win32;
using VniroResearch.UI.ViewModels;

namespace VniroResearch.UI.Views.Pages;

public partial class ResearchCardPage : Page
{
    private readonly ResearchCardViewModel _viewModel;

    public ResearchCardPage(ResearchCardViewModel viewModel)
    {
        _viewModel = viewModel;
        DataContext = viewModel;
        InitializeComponent();
        Loaded += async (_, _) => await _viewModel.LoadDictionariesAsync();
    }

    private async void GenerateProtocol_Click(object sender, RoutedEventArgs e)
    {
        var dialog = new SaveFileDialog
        {
            Filter = "Word Document (*.docx)|*.docx",
            FileName = $"Протокол_{DateTime.Now:yyyyMMdd}.docx"
        };
        if (dialog.ShowDialog() == true)
            await _viewModel.GenerateProtocolToFileAsync(dialog.FileName);
    }

    private async void AttachFile_Click(object sender, RoutedEventArgs e)
    {
        var dialog = new OpenFileDialog();
        if (dialog.ShowDialog() == true)
            await _viewModel.AttachFileAsync(dialog.FileName);
    }
}
