using System;
using System.IO;
using System.Security;
using System.Security.Cryptography;
using System.Text;
using Microsoft.Win32;

enum CloseAction { Ask, Tray, Exit }

sealed class DesktopPreferences
{
    const string Key = @"Software\PppoeHotspot\UI";
    public static readonly int[] RefreshChoices = { 2, 5, 10 };
    public string Band { get; set; } = "2.4";
    public int UpstreamIndex { get; set; }
    public string Password { get; set; } = "";
    public bool PrepareOnLaunch { get; set; } = true;
    public int RefreshSeconds { get; set; } = 2;
    public CloseAction CloseBehavior { get; set; } = CloseAction.Ask;

    public static DesktopPreferences Load() {
        var settings = new DesktopPreferences();
        try {
            using (var key = Registry.CurrentUser.OpenSubKey(Key)) {
                if (key?.GetValue("UpstreamIndex") is int upstream && upstream >= 0 && upstream <= 2)
                    settings.UpstreamIndex = upstream;
                var band = key?.GetValue("Band") as string;
                if (band == "auto" || band == "2.4" || band == "5") settings.Band = band;
                if (key?.GetValue("HotspotPassword") is byte[] secret) {
                    try { settings.Password = Encoding.ASCII.GetString(ProtectedData.Unprotect(secret, null, DataProtectionScope.CurrentUser)); }
                    catch (CryptographicException) { settings.Password = ""; }
                }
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
                if (Password.Length == 0) key.DeleteValue("HotspotPassword", false);
                else key.SetValue("HotspotPassword", ProtectedData.Protect(Encoding.ASCII.GetBytes(Password),
                    null, DataProtectionScope.CurrentUser), RegistryValueKind.Binary);
                key.SetValue("Band", Band);
                key.SetValue("UpstreamIndex", UpstreamIndex, RegistryValueKind.DWord);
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
        error is UnauthorizedAccessException || error is IOException || error is SecurityException || error is CryptographicException;
}
