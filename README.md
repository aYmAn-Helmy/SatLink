# SatLink

مشغّل ويندوز مستقل لمشاهدة قنوات **Senator Black AI** والتحكم في الرسيفر عبر الشبكة المحلية. يعتمد على بروتوكول الاتصال المستخدم في تطبيق UT4B V2.

## التحميل

| المنصة | الملف |
| --- | --- |
| Windows 10 / 11 x64 | [SatLink Desktop 1.1.0](https://github.com/aYmAn-Helmy/SatLink/releases/download/v1.1.0/SatLink-Desktop-1.1-Windows-x64.zip) |
| Android | [UT4B V2 الأصلي](https://github.com/aYmAn-Helmy/SatLink/releases/download/v1.0.0/UT4B_V2.apk) |

تطبيق أندرويد مرجع بصيغته الأصلية. الكود المصدري المتاح هنا لنسخة الكمبيوتر. الإصدار تجريبي وغير موقّع رقميًا. اختُبر البث بمحاكي للرسيفر على لينكس. لم تُختبر نسخة ويندوز على جهاز استقبال فعلي بعد.

## التشغيل

1. فك ضغط ملف ويندوز بالكامل واترك مجلد `media` بجوار `SatLink-Desktop.exe`.
2. وصّل الكمبيوتر والرسيفر بنفس الراوتر وافتح قناة فضائية على التلفزيون.
3. شغّل البرنامج واضغط **بحث تلقائي عن الرسيفر** أو أدخل عنوان IP الخاص به.

تفتح الواجهة العربية محليًا باستخدام Edge أو Chrome. يتضمن الملف FFmpeg، ولا يحتاج إلى تثبيت VLC. المشاهدة المستقلة هي الافتراضية. يمكن تفعيل التحكم في التلفزيون أو متابعة الريموت من الإعدادات. يمرّر البرنامج فيديو H.264 المتوافق بدون إعادة ترميز ويحاول استعادة البث تلقائيًا. استقبال ترددين معًا يعتمد على الرسيفر.

يمكنك البحث بالاسم والرقم والتردد، وحفظ المفضلة، ومتابعة الريموت، واختيار المسار الصوتي، وعرض دليل البرامج وقراءات الإشارة عند توفّرها.

[دليل الاستخدام بالعربية](Readme-ar.txt) · [بصمات النسخة الأصلية](SHA256SUMS) · [المكونات والتراخيص](support/licenses/Notices.txt)

## Build and test

The Go source and local web interface live in [desktop](desktop). Original v1.0 release binaries are also stored in numbered parts under `packages/`. To recover both original v1.0 downloads from a clone without GitHub Releases, run `python tools/restore.py`. It verifies both SHA-256 hashes before installing the files locally.

To build the Windows x64 ZIP, use Python 3, Go 1.25+, Node.js 20+ and npm. Run from the repository root.

```sh
python tools/restore.py
npm ci --prefix tools
python tools/build.py
```

The build extracts the channel logos from the supplied APK, cross-compiles the desktop client and packages a checksum-verified FFmpeg helper. To extract only the logos, use `python tools/build.py --assets-only`.

For Linux tests, install FFmpeg. The optional browser test needs Python Playwright and Chromium. Set `CHROMIUM` to a browser executable to override Playwright’s default.

```sh
python tools/restore.py
python tools/build.py --assets-only
sh test/sample.sh
cd desktop
go test -race ./...
bash ../test/run.sh
```

The simulator uses generated test signals. No live satellite feed, receiver settings, or personal channel list is bundled.
