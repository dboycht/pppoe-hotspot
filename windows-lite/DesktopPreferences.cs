using System;
using System.IO;
using System.Security;
using Microsoft.Win32;

enum CloseAction { Ask, Tray, Exit }

sealed class DesktopPreferences
{
    const string Key = @"Software\PppoeHotspot\UI";
    public static readonly int[] RefreshChoices = { 2, 5, 10 };
    public bool PrepareOnLaunch { get; set; } = true;
    public int RefreshSeconds { get; set; } = 2;
    public CloseAction CloseBehavior { get; set; } = CloseAction.Ask;

    public static DesktopPreferences Load() {
        var settings = new DesktopPreferences();
        try {
            using (var key = Registry.CurrentUser.OpenSubKey(Key)) {
                if (key?.GetValue("PrepareOnLaunch") is int prepare) settings.PrepareOnLaunch = prepare != 0;
                if (key?.GetValue("RefreshSeconds") is int refresh && Array.IndexOf(RefreshChoices, refresh) >= 0)
                    settings.RefreshSeconds = refresh;
                if (key?.GetValue("CloseBehavior") is int close && Enum.IsDefined(typeof(CloseAction), close))
                    settings.CloseBehavior = (CloseAction)close;
            }
        } catch (Exception error) when (RegistryError(error)) { }
        return settings;
    }

    public bool Save() {
        try {
            using (var key = Registry.CurrentUser.CreateSubKey(Key)) {
                if (key == null) return false;
                key.SetValue("PrepareOnLaunch", PrepareOnLaunch ? 1 : 0, RegistryValueKind.DWord);
                key.SetValue("RefreshSeconds", RefreshSeconds, RegistryValueKind.DWord);
                key.SetValue("CloseBehavior", (int)CloseBehavior, RegistryValueKind.DWord);
            }
            return true;
        } catch (Exception error) when (RegistryError(error)) {
            return false;
        }
    }

    static bool RegistryError(Exception error) =>
        error is UnauthorizedAccessException || error is IOException || error is SecurityException;
}
