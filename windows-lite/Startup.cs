using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Security.Principal;
using System.Threading;
using System.Windows.Forms;

static class Startup
{
    const string RestartArgument = "--administrator-restart";

    [STAThread]
    static void Main(string[] args)
    {
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);

        bool administrator;
        using (var identity = WindowsIdentity.GetCurrent())
            administrator = new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator);

        string executable = Application.ExecutablePath;
        if (!administrator && Array.IndexOf(args, RestartArgument) < 0 &&
            MessageBox.Show("启动热点需要管理员权限。是否授权？选择“否”可查看只读预检。",
                "PPPoE 热点", MessageBoxButtons.YesNo, MessageBoxIcon.Question,
                MessageBoxDefaultButton.Button2) == DialogResult.Yes) {
            try {
                using (Process child = Process.Start(new ProcessStartInfo(executable, RestartArgument) {
                    UseShellExecute = true,
                    Verb = "runas",
                    WorkingDirectory = Path.GetDirectoryName(executable)
                })) {
                    if (child != null) return;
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
                Application.Run(new HotspotForm(administrator));
            } finally {
                instance.ReleaseMutex();
            }
        }
    }
}
