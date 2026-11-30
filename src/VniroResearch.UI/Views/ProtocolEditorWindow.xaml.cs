using System.Windows;
using Microsoft.Win32;
using VniroResearch.UI.ViewModels;
using Wpf.Ui.Controls;

namespace VniroResearch.UI.Views;

public partial class ProtocolEditorWindow : FluentWindow
{
    private readonly ProtocolEditorViewModel _viewModel;

    public ProtocolEditorWindow(ProtocolEditorViewModel viewModel)
    {
        _viewModel = viewModel;
        DataContext = viewModel;
        InitializeComponent();
    }

    private void Refresh_Click(object sender, RoutedEventArgs e) => _viewModel.RefreshPreview();

    private async void SaveDocx_Click(object sender, RoutedEventArgs e)
    {
        try
        {
            _viewModel.RefreshPreview();
            var dialog = new SaveFileDialog
            {
                Filter = "Word Document (*.docx)|*.docx",
                FileName = $"Протокол_{_viewModel.DocumentNumber}_{DateTime.Now:yyyyMMdd}.docx"
            };
            if (dialog.ShowDialog() == true)
            {
                await _viewModel.ExportDocxAsync(dialog.FileName);
                DialogResult = true;
                Close();
            }
        }
        catch (Exception ex)
        {
            System.Windows.MessageBox.Show(
                this,
                $"Не удалось сохранить файл протокола:\n{ex.Message}\n\nПроверьте, не открыт ли файл в Microsoft Word.",
                "Ошибка сохранения протокола",
                System.Windows.MessageBoxButton.OK,
                System.Windows.MessageBoxImage.Error);
        }
    }

    private void Close_Click(object sender, RoutedEventArgs e) => Close();
}
