<div dir="rtl">

# مكتبة المانجا على الآيفون

أمر `serve` يشغّل خادم صغير على الماك. الخادم يحمّل الفصول الجديدة للمسلسلات اللي تتابعها بشكل تلقائي، ويعرضها في قارئ بواجهة عربية تفتحه من سفاري على الآيفون وتضيفه للشاشة الرئيسية كأنه تطبيق.

## التشغيل لأول مرة على الماك

1. ثبّت Go (مرة وحدة بس):

   ```bash
   brew install go
   ```

2. نزّل نسختك من البرنامج وابنِها:

   ```bash
   git clone https://github.com/Hmani-9/manga-downloader
   cd manga-downloader
   go build -tags nodynamic -o manga-downloader .
   ```

3. أضف المسلسلات اللي تتابعها. أسهل طريقة تكون من تبويب **Library** في تطبيق Manga Downloader، أو تعدّل الملف بنفسك:
   `~/Library/Application Support/manga-downloader/series.yaml`

   ```yaml
   defaults:
     format: cbz          # القارئ يفتح CBZ و EPUB والصور العادية
     output-dir: ~/Manga
   series:
     - https://azorafly.com/series/...
     - url: https://mangadex.org/title/...
       language: ar
   ```

4. شغّل الخادم:

   ```bash
   ./manga-downloader serve --pin 1234
   ```

   يطبع لك رابط مثل `http://Ahmads-MacBook.local:8080`.

5. على الآيفون، وانت على نفس شبكة الواي فاي: افتح الرابط في **سفاري**، واكتب الرقم السري، وبعدها اضغط زر المشاركة ثم **إضافة إلى الشاشة الرئيسية**.

## الخيارات

| الخيار | المعنى | الافتراضي |
| --- | --- | --- |
| `--addr` | العنوان والمنفذ | `:8080` |
| `--update-every` | كل كم يحدّث المكتبة (`0` يعني بس لما تضغط "حدّث الآن") | `6h` |
| `--pin` | رقم سري يُطلب مرة وحدة على كل جهاز | بدون |
| `--dir` | مجلد تقرأ منه بدل مجلدات `series.yaml` (تقدر تكرره) | — |

## في القارئ

- **المكتبة**: المسلسلات مرتبة من الأحدث، وعلى كل مسلسل عدد الفصول الجديدة من آخر مرة فتحته، وفيها زر **حدّث الآن**.
- **المسلسل**: قائمة الفصول، والفصول المقروءة باهتة، وزر **كمّل القراءة** يرجعك لنفس الصفحة اللي وقفت عندها.
- **القراءة**: وضع **تمرير** للويبتون، ووضع **صفحة صفحة** للمانجا. في وضع صفحة صفحة تقلّب من اليمين لليسار، يعني تضغط على يسار الشاشة أو تسحب عشان تروح للصفحة الجاية.
- القراءة والتقدّم ينحفظون على الجوال نفسه.

## يشتغل لحاله مع تشغيل الماك (اختياري)

احفظ هذا الملف في `~/Library/LaunchAgents/com.hmani.manga-reader.plist`، وغيّر المسار لمكان البرنامج عندك:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.hmani.manga-reader</string>
  <key>ProgramArguments</key>
  <array>
    <string>/Users/YOU/manga-downloader/manga-downloader</string>
    <string>serve</string>
    <string>--pin</string><string>1234</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/tmp/manga-reader.log</string>
  <key>StandardErrorPath</key><string>/tmp/manga-reader.log</string>
</dict>
</plist>
```

وبعدها شغّله:

```bash
launchctl load ~/Library/LaunchAgents/com.hmani.manga-reader.plist
```

> الماك لازم يكون شغّال ومتصل بالشبكة عشان يحمّل الفصول وتقدر تقرا من الآيفون. وإذا طلب منك macOS السماح باتصالات الشبكة الواردة، وافق.

</div>
