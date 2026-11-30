using System.Collections.ObjectModel;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Interfaces;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Entities;

namespace VniroResearch.UI.ViewModels;

public partial class AdminViewModel(
    IAppDbContext db,
    UserManagementService userService,
    DictionaryService dictionaryService) : ObservableObject
{
    [ObservableProperty] private string _newFullName = string.Empty;
    [ObservableProperty] private string _newPosition = string.Empty;
    [ObservableProperty] private string _newLogin = string.Empty;
    [ObservableProperty] private string _newPassword = string.Empty;
    [ObservableProperty] private Role? _selectedRole;
    [ObservableProperty] private Department? _selectedDepartment;
    [ObservableProperty] private User? _selectedUser;

    [ObservableProperty] private string _statusMessage = string.Empty;
    [ObservableProperty] private bool _hasStatus;
    [ObservableProperty] private bool _isError;

    public ObservableCollection<AuditLog> RecentLogs { get; } = [];
    public ObservableCollection<User> Users { get; } = [];
    public ObservableCollection<Role> Roles { get; } = [];
    public ObservableCollection<Department> Departments { get; } = [];

    [RelayCommand]
    public async Task LoadAsync()
    {
        Users.Clear();
        foreach (var u in await userService.GetUsersAsync())
            Users.Add(u);

        Roles.Clear();
        foreach (var r in await userService.GetRolesAsync())
            Roles.Add(r);
        SelectedRole ??= Roles.FirstOrDefault();

        Departments.Clear();
        foreach (var d in await dictionaryService.GetDepartmentsAsync())
            Departments.Add(d);
        SelectedDepartment ??= Departments.FirstOrDefault();

        RecentLogs.Clear();
        foreach (var l in await db.AuditLogs.OrderByDescending(x => x.TimestampUtc).Take(100).ToListAsync())
            RecentLogs.Add(l);
    }

    [RelayCommand]
    public async Task CreateUserAsync()
    {
        if (SelectedRole is null || SelectedDepartment is null)
        {
            SetStatus("Выберите роль и подразделение.", true);
            return;
        }

        var res = await userService.CreateUserAsync(
            NewFullName,
            NewPosition,
            NewLogin,
            NewPassword,
            SelectedDepartment.Id,
            SelectedRole.Id);

        if (!res.IsSuccess)
        {
            SetStatus(res.Error ?? "Ошибка создания пользователя.", true);
            return;
        }

        NewFullName = string.Empty;
        NewPosition = string.Empty;
        NewLogin = string.Empty;
        NewPassword = string.Empty;
        await LoadAsync();
        SetStatus($"Пользователь «{res.Value!.Login}» создан.", false);
    }

    [RelayCommand]
    public async Task DeleteSelectedUserAsync()
    {
        if (SelectedUser is null)
        {
            SetStatus("Выберите пользователя в таблице.", true);
            return;
        }

        if (System.Windows.Application.Current?.MainWindow is { } owner &&
            System.Windows.MessageBox.Show(
                owner,
                $"Удалить пользователя «{SelectedUser.FullName}» ({SelectedUser.Login})?",
                "Подтверждение удаления",
                System.Windows.MessageBoxButton.YesNo,
                System.Windows.MessageBoxImage.Question) != System.Windows.MessageBoxResult.Yes)
        {
            return;
        }

        var res = await userService.DeleteUserAsync(SelectedUser.Id);
        if (!res.IsSuccess)
        {
            SetStatus(res.Error ?? "Ошибка удаления.", true);
            return;
        }

        SelectedUser = null;
        await LoadAsync();
        SetStatus("Учётная запись удалена.", false);
    }

    private void SetStatus(string msg, bool isError)
    {
        StatusMessage = msg;
        IsError = isError;
        HasStatus = true;
    }
}
