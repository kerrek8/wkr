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
    [NotifyCanExecuteChangedFor(nameof(SignInCommand))]
    private bool _isBusy;

    [ObservableProperty]
    [NotifyCanExecuteChangedFor(nameof(SignInCommand))]
    private bool _isDbReady = true;

    [ObservableProperty]
    private string? _statusNote;

    public event Action? LoginSucceeded;

    private bool CanSignIn() => !IsBusy && IsDbReady;

    public async void AttachDatabaseInitTask(Task dbInitTask)
    {
        if (dbInitTask.IsCompleted) return;
        IsDbReady = false;
        StatusNote = "Подключение к базе данных и проверка миграций...";
        try
        {
            await dbInitTask;
        }
        finally
        {
            IsDbReady = true;
            StatusNote = null;
        }
    }

    [RelayCommand(CanExecute = nameof(CanSignIn))]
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
