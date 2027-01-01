using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;

static class Startup
{
    const string RestartArgument = "--administrator-restart";

    [DllImport("user32.dll")]
    [return: MarshalAs(UnmanagedType.Bool)]
    static extern bool AllowSetForegroundWindow(int processId);

    [DllImport("user32.dll")]
    static extern IntPtr GetForegroundWindow();

    [DllImport("user32.dll")]
    [return: MarshalAs(UnmanagedType.Bool)]
    static extern bool SetForegroundWindow(IntPtr window);

    [DllImport("user32.dll")]
    [return: MarshalAs(UnmanagedType.Bool)]
    static extern bool BringWindowToTop(IntPtr window);

    [DllImport("user32.dll")]
    static extern uint GetWindowThreadProcessId(IntPtr window, IntPtr processId);

    [DllImport("user32.dll")]
    [return: MarshalAs(UnmanagedType.Bool)]
    static extern bool AttachThreadInput(uint thread, uint foregroundThread, [MarshalAs(UnmanagedType.Bool)] bool attach);

    [DllImport("kernel32.dll")]
    static extern uint GetCurrentThreadId();

    [STAThread]
    static void Main(string[] args)
    {
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);

        bool administrator;
        using (var identity = WindowsIdentity.GetCurrent())
            administrator = new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator);

        string executable = Application.ExecutablePath;
        bool administratorRestart = Array.IndexOf(args, RestartArgument) >= 0;
        if (!administrator && !administratorRestart &&
            MessageBox.Show("启动热点需要管理员权限。是否授权？选择“否”可查看只读预检。",
                "PPPoE 热点", MessageBoxButtons.YesNo, MessageBoxIcon.Question,
                MessageBoxDefaultButton.Button2) == DialogResult.Yes) {
            try {
                using (Process child = Process.Start(new ProcessStartInfo(executable, RestartArgument) {
                    UseShellExecute = true,
                    Verb = "runas",
                    WorkingDirectory = Path.GetDirectoryName(executable)
                })) {
                    if (child != null) {
                        AllowSetForegroundWindow(child.Id);
                        return;
                    }
                }
            } catch (Win32Exception error) {
                if (error.NativeErrorCode != 1223)
                    MessageBox.Show(error.Message, "管理员启动失败", MessageBoxButtons.OK, MessageBoxIcon.Warning);
            } catch (InvalidOperationException error) {
                MessageBox.Show(error.Message, "管理员启动失败", MessageBoxButtons.OK, MessageBoxIcon.Warning);
            }
        }

        using (var instance = new Mutex(false, @"Local\PppoeHotspotDesktop")) {
            try {
                if (!instance.WaitOne(0)) return;
            } catch (AbandonedMutexException) { }
            try {
                var window = new HotspotForm(administrator);
                if (administrator && administratorRestart)
                    window.Shown += (_, __) => window.BeginInvoke(new Action(() => PresentRestartedWindow(window)));
                Application.Run(window);
            } finally {
                instance.ReleaseMutex();
            }
        }
    }

    // UAC starts the elevated process from a service rather than the foreground
    // process, so Windows keeps the caller in front and can hand focus back to
    // it once the secure desktop closes. Raise the window until it holds the
    // foreground for a moment.
    static async void PresentRestartedWindow(Form window) {
        IntPtr handle = window.Handle;
        int held = 0;
        for (int attempt = 0; attempt < 12; attempt++) {
            if (attempt > 0) await Task.Delay(100);
            if (window.IsDisposed || !window.Visible) return;
            if (GetForegroundWindow() != handle) {
                held = 0;
                ForceForeground(window, handle);
            } else if (++held >= 4) return;
        }
    }

    static void ForceForeground(Form window, IntPtr handle) {
        SetForegroundWindow(handle);
        if (GetForegroundWindow() == handle) return;

        // Z-order needs no foreground permission, so the window is at least visible
        // above the caller when Windows declines focus.
        window.TopMost = true;
        window.TopMost = false;

        // Sharing the foreground thread's input carries its foreground permission.
        uint current = GetCurrentThreadId();
        uint owner = GetWindowThreadProcessId(GetForegroundWindow(), IntPtr.Zero);
        if (owner == 0 || owner == current) return;
        AttachThreadInput(current, owner, true);
        try {
            BringWindowToTop(handle);
            SetForegroundWindow(handle);
        } finally {
            AttachThreadInput(current, owner, false);
        }
    }
}
