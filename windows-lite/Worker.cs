using System;
using System.Diagnostics;
using System.IO;
using System.Reflection;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;
using System.Security.Cryptography;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;

[DataContract]
sealed class WorkerReply
{
    [DataMember(Name = "upstream")] public string Upstream { get; set; }
    [DataMember(Name = "phase")] public string Phase { get; set; }
    [DataMember(Name = "error")] public string Error { get; set; }
    [DataMember(Name = "ssid")] public string Ssid { get; set; }
    [DataMember(Name = "password")] public string Password { get; set; }
    [DataMember(Name = "qr")] public string Qr { get; set; }
    [DataMember(Name = "diagnostic_json")] public string DiagnosticJson { get; set; }
    [DataMember(Name = "clients")] public HotspotClient[] Clients { get; set; }
    [DataMember(Name = "speed")] public HotspotSpeed Speed { get; set; }
}

[DataContract]
sealed class HotspotClient
{
    [DataMember(Name = "name")] public string Name { get; set; }
    [DataMember(Name = "mac")] public string Mac { get; set; }
    [DataMember(Name = "addresses")] public string[] Addresses { get; set; }
}

[DataContract]
sealed class HotspotSpeed
{
    [DataMember(Name = "upload")] public double Upload { get; set; }
    [DataMember(Name = "download")] public double Download { get; set; }
}

[DataContract]
sealed class StartSettings
{
    [DataMember(Name = "band")] public string Band { get; set; }
    [DataMember(Name = "password")] public string Password { get; set; }

    public string Command() {
        using (var bytes = new MemoryStream()) {
            new DataContractJsonSerializer(typeof(StartSettings)).WriteObject(bytes, this);
            return "start " + Encoding.UTF8.GetString(bytes.ToArray());
        }
    }
}

sealed class Worker : IDisposable
{
    readonly Process process;
    readonly DataContractJsonSerializer serializer = new DataContractJsonSerializer(typeof(WorkerReply));

    public Worker(bool diagnostics = false)
    {
        string path = Path.Combine(Application.StartupPath, "pppoe-hotspot-worker.exe");
        using (var executable = File.Open(path, FileMode.Open, FileAccess.Read, FileShare.Read))
        using (var hash = SHA256.Create())
        using (var stamp = new StreamReader(Assembly.GetExecutingAssembly().GetManifestResourceStream("Worker.Sha256"))) {
            string actual = BitConverter.ToString(hash.ComputeHash(executable)).Replace("-", "");
            if (!string.Equals(actual, stamp.ReadToEnd().Trim(), StringComparison.OrdinalIgnoreCase))
                throw new IOException("热点控制组件与此程序版本不匹配。请使用同一次构建中的两个文件。");
            process = Process.Start(new ProcessStartInfo(path) {
                Arguments = diagnostics ? "--diagnose" : "",
                UseShellExecute = false,
                CreateNoWindow = true,
                WorkingDirectory = Application.StartupPath,
                RedirectStandardInput = true,
                RedirectStandardOutput = true,
                StandardOutputEncoding = Encoding.UTF8
            });
        }
        if (process == null) throw new IOException("无法启动热点控制组件。");
    }

    public async Task<WorkerReply> Read()
    {
        string line = await process.StandardOutput.ReadLineAsync();
        if (line == null) throw new EndOfStreamException("热点控制组件已退出。");
        using (var packet = new MemoryStream(Encoding.UTF8.GetBytes(line))) {
            var reply = (WorkerReply)serializer.ReadObject(packet);
            if (reply == null || string.IsNullOrEmpty(reply.Phase))
                throw new IOException("热点控制组件返回了无效状态。");
            return reply;
        }
    }

    public async Task<WorkerReply> Send(string command)
    {
        await process.StandardInput.WriteLineAsync(command);
        await process.StandardInput.FlushAsync();
        return await Read();
    }

    public void Dispose()
    {
        try {
            process.StandardInput.Close();
        } catch (IOException) {
        } finally {
            process.Dispose();
        }
    }
}
