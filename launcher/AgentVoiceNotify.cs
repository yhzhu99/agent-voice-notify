using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Net;
using System.Text;
using System.Threading;
using System.Windows.Forms;
using Microsoft.Win32;

static class Program
{
    private static string repoPath;
    private static string nodePath;
    private static string entryPath;
    private static int port = 38472;
    private static NotifyIcon tray;
    private static Mutex mutex;
    private static System.Windows.Forms.Timer healthTimer;
    private static ToolStripMenuItem autostartItem;

    [STAThread]
    private static void Main(string[] args)
    {
        bool startup = HasArg(args, "--startup");
        bool install = HasArg(args, "--install-autostart");
        bool remove = HasArg(args, "--remove-autostart");

        repoPath = AppDomain.CurrentDomain.BaseDirectory.TrimEnd('\\');
        LoadConfig();

        if (install)
        {
            InstallAutostart();
            return;
        }
        if (remove)
        {
            RemoveAutostart();
            return;
        }
        bool created;
        mutex = new Mutex(true, "Global\\AgentVoiceNotifyLauncher", out created);
        if (!created)
        {
            if (!startup) OpenConsole();
            return;
        }

        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);

        CreateTray();
        bool healthy = EnsureDaemon();
        if (!startup) OpenConsole();
        if (!healthy)
        {
            tray.ShowBalloonTip(9000, "Agent Voice Notify", "后台服务启动失败。请打开控制台查看日志，或重新运行安装器。", ToolTipIcon.Error);
        }
        else
        {
            ShowFirstRunTip();
        }
        Application.Run();
    }

    private static bool HasArg(string[] args, string value)
    {
        foreach (string arg in args)
        {
            if (String.Equals(arg, value, StringComparison.OrdinalIgnoreCase)) return true;
        }
        return false;
    }

    private static void LoadConfig()
    {
        string file = Path.Combine(repoPath, "launcher.json");
        if (File.Exists(file))
        {
            string text = File.ReadAllText(file);
            nodePath = JsonString(text, "node");
            entryPath = JsonString(text, "entry");
            port = JsonInt(text, "port", port);
        }
        if (String.IsNullOrEmpty(nodePath)) nodePath = "node.exe";
        if (String.IsNullOrEmpty(entryPath)) entryPath = Path.Combine(repoPath, "bin", "avn.mjs");
    }

    private static string JsonString(string text, string key)
    {
        string marker = "\"" + key + "\"";
        int at = text.IndexOf(marker, StringComparison.OrdinalIgnoreCase);
        if (at < 0) return "";
        at = text.IndexOf(':', at + marker.Length);
        if (at < 0) return "";
        at = text.IndexOf('"', at + 1);
        if (at < 0) return "";
        int end = text.IndexOf('"', at + 1);
        if (end < 0) return "";
        return text.Substring(at + 1, end - at - 1).Replace("\\\\", "\\").Replace("\\\"", "\"");
    }

    private static int JsonInt(string text, string key, int fallback)
    {
        string marker = "\"" + key + "\"";
        int at = text.IndexOf(marker, StringComparison.OrdinalIgnoreCase);
        if (at < 0) return fallback;
        at = text.IndexOf(':', at + marker.Length);
        if (at < 0) return fallback;
        at++;
        while (at < text.Length && Char.IsWhiteSpace(text[at])) at++;
        int start = at;
        while (at < text.Length && Char.IsDigit(text[at])) at++;
        int value;
        if (at > start && Int32.TryParse(text.Substring(start, at - start), out value)) return value;
        return fallback;
    }

    private static bool Healthy()
    {
        try
        {
            HttpWebRequest request = (HttpWebRequest)WebRequest.Create("http://127.0.0.1:" + port + "/health");
            request.Timeout = 700;
            request.ReadWriteTimeout = 700;
            using (HttpWebResponse response = (HttpWebResponse)request.GetResponse())
            using (StreamReader reader = new StreamReader(response.GetResponseStream()))
            {
                return reader.ReadToEnd().IndexOf("\"ok\":true", StringComparison.OrdinalIgnoreCase) >= 0;
            }
        }
        catch
        {
            return false;
        }
    }

    private static bool EnsureDaemon()
    {
        if (Healthy()) return true;
        try
        {
            ProcessStartInfo info = new ProcessStartInfo();
            info.FileName = nodePath;
            info.Arguments = "\"" + entryPath + "\" daemon --port " + port;
            info.WorkingDirectory = repoPath;
            info.UseShellExecute = false;
            info.CreateNoWindow = true;
            info.WindowStyle = ProcessWindowStyle.Hidden;
            Process.Start(info);
        }
        catch
        {
            return false;
        }

        for (int attempt = 0; attempt < 20; attempt++)
        {
            Thread.Sleep(150);
            if (Healthy()) return true;
        }
        return false;
    }

    private static void ShowFirstRunTip()
    {
        string directory = Path.Combine(
            Environment.GetFolderPath(Environment.SpecialFolder.UserProfile),
            ".agent-voice-notify");
        string marker = Path.Combine(directory, "launcher-seen");
        if (File.Exists(marker)) return;
        try
        {
            Directory.CreateDirectory(directory);
            File.WriteAllText(marker, DateTime.UtcNow.ToString("o"));
        }
        catch
        {
        }
        tray.ShowBalloonTip(
            9000,
            "Agent Voice Notify",
            "已在后台运行。右键托盘图标 → 打开控制台；双击图标也可以。",
            ToolTipIcon.Info);
    }

    private static void OpenConfigFolder()
    {
        try
        {
            string directory = Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.UserProfile),
                ".agent-voice-notify");
            Directory.CreateDirectory(directory);
            Process.Start("explorer.exe", "\"" + directory + "\"");
        }
        catch
        {
        }
    }

    private static void OpenConsole()
    {
        try
        {
            ProcessStartInfo info = new ProcessStartInfo("http://127.0.0.1:" + port + "/");
            info.UseShellExecute = true;
            Process.Start(info);
        }
        catch
        {
        }
    }

    private static string Post(string path, string json)
    {
        try
        {
            HttpWebRequest request = (HttpWebRequest)WebRequest.Create("http://127.0.0.1:" + port + path);
            request.Method = "POST";
            request.ContentType = "application/json";
            request.Timeout = 2500;
            request.ReadWriteTimeout = 2500;
            byte[] data = Encoding.UTF8.GetBytes(json);
            request.ContentLength = data.Length;
            using (Stream stream = request.GetRequestStream())
            {
                stream.Write(data, 0, data.Length);
            }
            using (HttpWebResponse response = (HttpWebResponse)request.GetResponse())
            using (StreamReader reader = new StreamReader(response.GetResponseStream()))
            {
                return reader.ReadToEnd();
            }
        }
        catch
        {
            return "";
        }
    }

    private static void StopDaemon()
    {
        Post("/api/shutdown", "{}");
    }

    private static void CreateTray()
    {
        tray = new NotifyIcon();
        try
        {
            tray.Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
        }
        catch
        {
            tray.Icon = SystemIcons.Information;
        }
        if (tray.Icon == null) tray.Icon = SystemIcons.Information;
        tray.Text = "Agent Voice Notify · 双击打开控制台";
        tray.Visible = true;
        tray.DoubleClick += delegate { OpenConsole(); };
        tray.BalloonTipClicked += delegate { OpenConsole(); };

        ContextMenuStrip menu = new ContextMenuStrip();
        menu.Items.Add("打开控制台（双击图标）", null, delegate { OpenConsole(); });
        menu.Items.Add("试听", null, delegate { Post("/api/test", "{}"); });

        autostartItem = new ToolStripMenuItem("开机启动");
        autostartItem.CheckOnClick = true;
        autostartItem.Checked = IsAutostartEnabled();
        autostartItem.Click += delegate
        {
            if (autostartItem.Checked) InstallAutostart();
            else RemoveAutostart();
        };
        menu.Items.Add(autostartItem);

        menu.Items.Add(new ToolStripSeparator());
        menu.Items.Add("暂停 30 分钟", null, delegate { Post("/api/pause", "{\"minutes\":30}"); });
        menu.Items.Add("恢复播报", null, delegate { Post("/api/pause", "{\"minutes\":0}"); });
        menu.Items.Add("打开配置与日志", null, delegate { OpenConfigFolder(); });
        menu.Items.Add(new ToolStripSeparator());
        menu.Items.Add("停止服务并退出", null, delegate
        {
            StopDaemon();
            tray.Visible = false;
            Application.Exit();
        });
        menu.Items.Add("退出托盘（保留后台）", null, delegate
        {
            tray.Visible = false;
            Application.Exit();
        });
        tray.ContextMenuStrip = menu;

        healthTimer = new System.Windows.Forms.Timer();
        healthTimer.Interval = 15000;
        healthTimer.Tick += delegate { EnsureDaemon(); };
        healthTimer.Start();
    }

    private static bool IsAutostartEnabled()
    {
        using (RegistryKey key = Registry.CurrentUser.OpenSubKey(
            "Software\\Microsoft\\Windows\\CurrentVersion\\Run", false))
        {
            return key != null && key.GetValue("AgentVoiceNotify") != null;
        }
    }

    private static void InstallAutostart()
    {
        using (RegistryKey key = Registry.CurrentUser.OpenSubKey(
            "Software\\Microsoft\\Windows\\CurrentVersion\\Run", true))
        {
            key.SetValue("AgentVoiceNotify", "\"" + Application.ExecutablePath + "\" --startup");
        }
    }

    private static void RemoveAutostart()
    {
        using (RegistryKey key = Registry.CurrentUser.OpenSubKey(
            "Software\\Microsoft\\Windows\\CurrentVersion\\Run", true))
        {
            key.DeleteValue("AgentVoiceNotify", false);
        }
    }
}
