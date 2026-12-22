using System.Diagnostics;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using Jellyfin.Database.Implementations.Entities;
using MediaBrowser.Common.Configuration;
using MediaBrowser.Common.Plugins;
using MediaBrowser.Controller;
using MediaBrowser.Controller.Drawing;
using MediaBrowser.Controller.Entities;
using MediaBrowser.Controller.Entities.Movies;
using MediaBrowser.Controller.Library;
using MediaBrowser.Controller.Plugins;
using MediaBrowser.Model.Drawing;
using MediaBrowser.Model.Dto;
using MediaBrowser.Model.Entities;
using MediaBrowser.Model.Plugins;
using MediaBrowser.Model.Serialization;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Logging;
using SkiaSharp;

namespace BadgarrTrial;

public class TrialConfig : BasePluginConfiguration
{
    public bool Enabled { get; set; } = true;
    public bool ChangeTags { get; set; } = true;
    public string Text { get; set; } = "4K";
    public string Color { get; set; } = "#1E88E5";
}

public class Plugin : BasePlugin<TrialConfig>
{
    public Plugin(IApplicationPaths paths, IXmlSerializer xml) : base(paths, xml) => Instance = this;
    public static Plugin? Instance { get; private set; }
    public override string Name => "BadgARR Trial";
    public override Guid Id => Guid.Parse("5b1f3c52-6f0e-4a43-9f0b-2d8a7f1c0a11");

    /// <summary>Changes whenever the badge would look different; empty when off.</summary>
    public static string Print()
    {
        var c = Instance?.Configuration;
        return c is null || !c.Enabled ? "" : c.Text + "|" + c.Color;
    }
}

public class Registrator : IPluginServiceRegistrator
{
    public void RegisterServices(IServiceCollection services, IServerApplicationHost host)
    {
        services.AddSingleton<IStartupFilter, Filter>();
        // Wrap Jellyfin's own image processor, only to change the version tag of posters.
        var d = services.Last(s => s.ServiceType == typeof(IImageProcessor));
        services.Remove(d);
        services.AddSingleton<IImageProcessor>(sp => new TagProcessor(
            (IImageProcessor)(d.ImplementationInstance ?? d.ImplementationFactory?.Invoke(sp) ?? ActivatorUtilities.CreateInstance(sp, d.ImplementationType!))));
    }
}

public class Filter : IStartupFilter
{
    public Action<IApplicationBuilder> Configure(Action<IApplicationBuilder> next) => app => { app.UseMiddleware<PosterMiddleware>(); next(app); };
}

public sealed class TagProcessor(IImageProcessor inner) : IImageProcessor, IDisposable
{
    private static string Mark(string tag, bool poster)
    {
        var print = Plugin.Print();
        return !poster || print.Length == 0 || Plugin.Instance?.Configuration.ChangeTags != true
            ? tag : Convert.ToHexStringLower(MD5.HashData(Encoding.UTF8.GetBytes(tag + "|" + print)));
    }

    public IReadOnlyCollection<string> SupportedInputFormats => inner.SupportedInputFormats;
    public bool SupportsImageCollageCreation => inner.SupportsImageCollageCreation;
    public ImageDimensions GetImageDimensions(string path) => inner.GetImageDimensions(path);
    public ImageDimensions GetImageDimensions(BaseItem item, ItemImageInfo info) => inner.GetImageDimensions(item, info);
    public string GetImageBlurHash(string path) => inner.GetImageBlurHash(path);
    public string GetImageBlurHash(string path, ImageDimensions d) => inner.GetImageBlurHash(path, d);
    public string? GetImageCacheTag(string path, DateTime modified) => inner.GetImageCacheTag(path, modified);
    public string? GetImageCacheTag(BaseItemDto item, ChapterInfo image) => inner.GetImageCacheTag(item, image);
    public string GetImageCacheTag(BaseItem item, ItemImageInfo image) => Mark(inner.GetImageCacheTag(item, image), item is Movie && image.Type == ImageType.Primary);
    public string GetImageCacheTag(BaseItemDto item, ItemImageInfo image) => inner.GetImageCacheTag(item, image);
    public string? GetImageCacheTag(BaseItem item, ChapterInfo chapter) => inner.GetImageCacheTag(item, chapter);
    public string? GetImageCacheTag(User user) => inner.GetImageCacheTag(user);
    public Task<(string Path, string? MimeType, DateTime DateModified)> ProcessImage(ImageProcessingOptions o) => inner.ProcessImage(o);
    public IReadOnlyCollection<ImageFormat> GetSupportedImageOutputFormats() => inner.GetSupportedImageOutputFormats();
    public void CreateImageCollage(ImageCollageOptions o, string? name) => inner.CreateImageCollage(o, name);
    public void Dispose() => (inner as IDisposable)?.Dispose();
}

public partial class PosterMiddleware(RequestDelegate next, ILogger<PosterMiddleware> log, IApplicationPaths paths)
{
    [GeneratedRegex(@"/Items/([0-9a-f]{32}|[0-9a-f-]{36})/Images/Primary(/0)?/?$", RegexOptions.IgnoreCase)]
    private static partial Regex PosterPath();

    public async Task InvokeAsync(HttpContext ctx, ILibraryManager library)
    {
        var m = HttpMethods.IsGet(ctx.Request.Method) ? PosterPath().Match(ctx.Request.Path.Value ?? "") : Match.Empty;
        var print = Plugin.Print();
        if (!m.Success || print.Length == 0 || !Guid.TryParse(m.Groups[1].Value, out var id) || id == Guid.Empty || library.GetItemById(id) is not Movie item)
        {
            await next(ctx).ConfigureAwait(false);
            return;
        }

        // Without a tag the date is that of the poster file, which does not change with the badge.
        ctx.Request.Headers.Remove("Range");
        if (!ctx.Request.Query.ContainsKey("tag")) { ctx.Request.Headers.Remove("If-Modified-Since"); }

        var stamp = item.GetImageInfo(ImageType.Primary, 0)?.DateModified.Ticks ?? 0;
        var key = Convert.ToHexStringLower(MD5.HashData(Encoding.UTF8.GetBytes($"{id:N}|{ctx.Request.QueryString}|{ctx.Request.Headers.Accept}|{stamp}|{print}")));
        var file = Path.Combine(paths.CachePath, "badgarr-trial", key[..2], key);

        var body = ctx.Response.Body;
        using var held = new MemoryStream();
        ctx.Response.Body = held;
        try { await next(ctx).ConfigureAwait(false); }
        finally { ctx.Response.Body = body; }

        held.Position = 0;
        var type = ctx.Response.ContentType ?? "";
        if (ctx.Response.StatusCode != 200 || held.Length == 0 || !type.StartsWith("image/", StringComparison.Ordinal))
        {
            await held.CopyToAsync(body).ConfigureAwait(false);
            return;
        }

        byte[] output;
        try
        {
            if (File.Exists(file)) { output = await File.ReadAllBytesAsync(file).ConfigureAwait(false); ctx.Response.Headers["X-Trial"] = "stored"; }
            else
            {
                var sw = Stopwatch.StartNew();
                output = Draw(held.ToArray(), type);
                ctx.Response.Headers["X-Trial"] = $"drawn {sw.Elapsed.TotalMilliseconds:F1} ms";
                Directory.CreateDirectory(Path.GetDirectoryName(file)!);
                var tmp = file + "." + Guid.NewGuid().ToString("N");
                await File.WriteAllBytesAsync(tmp, output).ConfigureAwait(false);
                File.Move(tmp, file, true);
            }
        }
        catch (Exception e)
        {
            log.LogWarning(e, "Badge not drawn; sending the normal poster");
            output = held.ToArray();
            ctx.Response.Headers["X-Trial"] = "failed";
        }

        ctx.Response.ContentLength = output.Length;
        await body.WriteAsync(output).ConfigureAwait(false);
    }

    private static byte[] Draw(byte[] input, string type)
    {
        var c = Plugin.Instance!.Configuration;
        using var bmp = SKBitmap.Decode(input) ?? throw new InvalidDataException("not an image");
        using var canvas = new SKCanvas(bmp);
        float w = bmp.Width, h = w * 0.13f, pad = w * 0.04f;
        using var font = new SKFont(SKTypeface.FromFamilyName(null, SKFontStyle.Bold), h * 0.68f);
        using var ink = new SKPaint { Color = SKColors.White, IsAntialias = true };
        using var plate = new SKPaint { Color = SKColor.Parse(c.Color), IsAntialias = true };
        var tw = font.MeasureText(c.Text);
        canvas.DrawRoundRect(new SKRect(pad, pad, pad + tw + h * 0.7f, pad + h), h * 0.22f, h * 0.22f, plate);
        canvas.DrawText(c.Text, pad + h * 0.35f, pad + h * 0.74f, SKTextAlign.Left, font, ink);
        canvas.Flush();
        using var img = SKImage.FromBitmap(bmp);
        var format = type.Contains("webp") ? SKEncodedImageFormat.Webp : type.Contains("png") ? SKEncodedImageFormat.Png : SKEncodedImageFormat.Jpeg;
        using var data = img.Encode(format, 90);
        return data.ToArray();
    }
}
