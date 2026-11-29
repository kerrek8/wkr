using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.Services;

namespace VniroResearch.UI.ViewModels;

public partial class LoginViewModel(AuthService authService) : ObservableObject
{
    [ObservableProperty]
    private string _login = string.Empty;

    [ObservableProperty]
    private string _password = string.Empty;

    [ObservableProperty]
    private string? _errorMessage;

    [ObservableProperty]
    private bool _isBusy;

    public event Action? LoginSucceeded;

    [RelayCommand]
    private async Task SignInAsync()
    {
        ErrorMessage = null;
        IsBusy = true;
        try
        {
            var result = await authService.LoginAsync(Login, Password);
            if (!result.IsSuccess)
            {
                ErrorMessage = result.Error ?? "Ошибка входа.";
                return;
            }

            LoginSucceeded?.Invoke();
        }
        catch (Exception ex)
        {
            ErrorMessage = $"Ошибка подключения к БД: {ex.Message}";
        }
        finally
        {
            IsBusy = false;
        }
    }
}
