using System.Collections.ObjectModel;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;

namespace VniroResearch.UI.ViewModels;

public partial class AdminViewModel(IAppDbContext db) : ObservableObject
{
    public ObservableCollection<AuditLog> RecentLogs { get; } = [];
    public ObservableCollection<User> Users { get; } = [];

    [RelayCommand]
    public async Task LoadAsync()
    {
        Users.Clear();
        foreach (var u in await db.Users.Include(x => x.Role).OrderBy(x => x.FullName).ToListAsync())
            Users.Add(u);

        RecentLogs.Clear();
        foreach (var l in await db.AuditLogs.OrderByDescending(x => x.TimestampUtc).Take(100).ToListAsync())
            RecentLogs.Add(l);
    }
}
