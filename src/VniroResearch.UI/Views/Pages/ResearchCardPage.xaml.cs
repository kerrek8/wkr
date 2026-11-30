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

    private async void OpenProtocolEditor_Click(object sender, RoutedEventArgs e)
    {
        var editorVm = await _viewModel.CreateProtocolEditorViewModelAsync();
        if (editorVm is null) return;

        var editorWindow = new ProtocolEditorWindow(editorVm)
        {
            Owner = Window.GetWindow(this)
        };
        if (editorWindow.ShowDialog() == true)
        {
            _viewModel.FeedbackMessage = "Протокол Word успешно сформирован и сохранён.";
            _viewModel.IsFeedbackError = false;
            _viewModel.HasFeedback = true;
        }
    }

    private async void AttachFile_Click(object sender, RoutedEventArgs e)
    {
        var dialog = new OpenFileDialog();
        if (dialog.ShowDialog() == true)
            await _viewModel.AttachFileAsync(dialog.FileName);
    }
}
