using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;
using System.Text;

[DataContract]
sealed class DesktopDiagnostic
{
    [DataMember(Name = "windows_build")] public uint WindowsBuild { get; set; }
    [DataMember(Name = "probes")] public Dictionary<string, string> Probes { get; set; }
    [DataMember(Name = "pppoe")] public Link[] Links { get; set; }
    [DataMember(Name = "wifi")] public Wireless[] WiFi { get; set; }
    [DataMember(Name = "default_routes")] public Route[] Routes { get; set; }
    [DataMember(Name = "winrt_profiles")] public Profile[] Profiles { get; set; }
    [DataMember(Name = "classic_ics")] public Sharing[] Shared { get; set; }
    [DataMember(Name = "pppoe_ipv4_default")] public string IPv4Evidence { get; set; }

    public static DesktopDiagnostic Parse(string json) {
        var parser = new DataContractJsonSerializer(typeof(DesktopDiagnostic),
            new DataContractJsonSerializerSettings { UseSimpleDictionaryFormat = true });
        using (var input = new MemoryStream(Encoding.UTF8.GetBytes(json)))
            return (DesktopDiagnostic)parser.ReadObject(input);
    }

    public string Format() {
        var text = new StringBuilder();
        text.AppendLine("Windows 内部版本    " + (WindowsBuild > 0 ? WindowsBuild.ToString() : "未读取"));
        text.AppendLine("PPPoE 上游    " + DefaultRouteText(IPv4Evidence));
        foreach (var link in Links ?? Array.Empty<Link>())
            text.AppendLine("    " + Value(link.Interface) + "    " + Value(link.Mapping));
        text.AppendLine().AppendLine("默认路由 · 接口代号 / 总成本");
        foreach (var route in Routes ?? Array.Empty<Route>())
            text.AppendLine("    IPv" + route.Family + "    " + Value(route.Interface) + "    " + (route.Cost?.ToString() ?? "未知"));
        text.AppendLine().AppendLine("无线网卡");
        foreach (var wifi in WiFi ?? Array.Empty<Wireless>())
            text.AppendLine("    " + Value(wifi.Interface) + "    " + (wifi.Physical ? "物理" : "虚拟") +
                "    驱动 " + Value(wifi.Driver));
        text.AppendLine().AppendLine("WinRT 连接配置 · 连通性 / 热点能力代码");
        foreach (var profile in Profiles ?? Array.Empty<Profile>())
            text.AppendLine("    " + Value(profile.Interface) + (profile.Preferred ? "  首选" : "") +
                "    " + (profile.Connectivity?.ToString() ?? "未知") + " / " + (profile.Capability?.ToString() ?? "未知"));
        string ics = null;
        Probes?.TryGetValue("classic_ics", out ics);
        text.AppendLine().AppendLine("Internet 连接共享（ICS）");
        text.AppendLine("    " + (ics == "ok"
            ? "已确认 · " + (Shared?.Length ?? 0) + " 个启用共享项"
            : "共享状态待确认 · " + Value(ics)));
        foreach (var sharing in Shared ?? Array.Empty<Sharing>())
            text.AppendLine("    " + Value(sharing.Interface) + "    " + Value(sharing.Role));
        text.AppendLine().AppendLine("探针");
        if (Probes != null)
            foreach (var probe in Probes.OrderBy(item => item.Key, StringComparer.Ordinal))
                text.AppendLine("    " + probe.Key + "    " + Value(probe.Value));
        return text.ToString();
    }

    static string Value(string value) => string.IsNullOrEmpty(value) ? "未知" : value;

    static string DefaultRouteText(string value) {
        switch (value) {
            case "pppoe_lowest_cost": return "PPPoE 为最低成本 IPv4 默认路由";
            case "other_interface": return "IPv4 默认路由位于其他接口";
            default: return Value(value);
        }
    }

    [DataContract]
    public sealed class Link {
        [DataMember(Name = "interface")] public string Interface { get; set; }
        [DataMember(Name = "mapping")] public string Mapping { get; set; }
    }
    [DataContract]
    public sealed class Wireless {
        [DataMember(Name = "interface")] public string Interface { get; set; }
        [DataMember(Name = "physical")] public bool Physical { get; set; }
        [DataMember(Name = "driver_version")] public string Driver { get; set; }
    }
    [DataContract]
    public sealed class Route {
        [DataMember(Name = "family")] public int Family { get; set; }
        [DataMember(Name = "interface")] public string Interface { get; set; }
        [DataMember(Name = "cost")] public ulong? Cost { get; set; }
    }
    [DataContract]
    public sealed class Profile {
        [DataMember(Name = "interface")] public string Interface { get; set; }
        [DataMember(Name = "preferred")] public bool Preferred { get; set; }
        [DataMember(Name = "connectivity_code")] public int? Connectivity { get; set; }
        [DataMember(Name = "shell_tethering_capability_code")] public int? Capability { get; set; }
    }
    [DataContract]
    public sealed class Sharing {
        [DataMember(Name = "interface")] public string Interface { get; set; }
        [DataMember(Name = "role")] public string Role { get; set; }
    }
}
