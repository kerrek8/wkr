using System.Windows;
using VniroResearch.UI.ViewModels;
using Wpf.Ui.Controls;

namespace VniroResearch.UI.Views;

public partial class LoginWindow : FluentWindow
{
    private readonly LoginViewModel _viewModel;

    public LoginWindow(LoginViewModel viewModel)
    {
        _viewModel = viewModel;
        DataContext = viewModel;
        InitializeComponent();

        _viewModel.LoginSucceeded += () =>
        {
            DialogResult = true;
            Close();
        };
    }

    private void PasswordInput_OnPasswordChanged(object sender, RoutedEventArgs e)
    {
        if (sender is PasswordBox pb)
            _viewModel.Password = pb.Password;
    }
}
