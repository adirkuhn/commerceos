# CommerceOS phone app

The CommerceOS app for Android and iPhone, built with Kotlin Multiplatform and
Compose Multiplatform: one Kotlin code base for the logic and the screens, with
small platform parts for the camera, the document scanner, the file picker,
the browser login and the phone's secret store.

What it does:

- **Connect**: scan the QR code under *Settings › Account › Mobile app* in the
  admin (`commerceos://connect?server=…`), or type the server address. The app
  reads `GET /api/v1/mobile/config`.
- **Sign in** in the system browser (Android Custom Tab, iOS
  `ASWebAuthenticationSession`) with PKCE. The browser comes back to
  `commerceos://auth?code=…` (or `commerceos://auth?error=cancelled` when the
  user cancels: the app says *Sign-in cancelled*); the app trades the code for
  a device token, kept in the Android Keystore / iOS Keychain, that works
  until it is revoked or goes unused for 90 days. A one-hour access
  token is fetched with it on start and whenever the server answers 401.
  There is no password on the phone. *Sign out* revokes the device on the
  server; so does revoking it in the *Phones* list on the Users settings page.
The signed-in app is laid out as the MoneyHarpy app: the shop in the top
bar with an account menu (the Expiring tab switch, Sign out), tabs at the
bottom and a round **+** button.

- **+**: *Take photo* (ML Kit document scanner / VisionKit) and *Upload
  file* (PDF or image) send to `POST /incoming-documents` (as
  `purchase_invoice`, like email-in; reading the document proposes its real
  kind) through an outbox
  on the phone that keeps trying until the server takes them. Hidden when
  the financial module is off or the user's role may not upload.
- **Home**: orders to pack (regular and frozen), to pick and to ship today,
  and *Needs attention*, built from `/dashboard/today` the way the admin's
  Today page builds it. Pull down to refresh.
- **Orders**: the picking queue (`GET /picking-queue`, all / regular /
  frozen, searched by order number or customer with `q`); an order shows
  its customer, ship-by or delivery day and the items to pick, each with
  the batches (lot, expiry, how many when split) its stock was taken from
  (`batches` on `GET /sales-orders/{id}`). Read only.
- **Products**: search (`GET /pms/products?search=`: every word may match
  anywhere, typos tolerated) or scan a barcode (EAN-13/8, UPC-A/E, Code
  128/39, ITF; `GET /pms/skus/barcode-lookup/{code}`). A product shows its
  price and sale price (*Change price*: a full-replace `PATCH
  /pms/skus/{id}`, confirmed first) and its stock rows: the general stock
  of each warehouse, then each batch not yet expired with its lot and
  expiry. Tapping a row opens its sheet: *Add* (received goods: `POST
  …/receive` with the batch, or a `receipt` movement through `POST
  …/movements` for the general stock), *Remove* (`POST
  …/mark-damaged-lost`, damaged, expired or lost) or *Recount* (`POST
  …/recount`, the difference is booked); the sheet shows what the row will
  hold and the button books it. *New batch* takes a lot, an expiry date
  and a quantity (`POST …/receive`). *Create promotion* makes a promotion
  for the SKU (`POST /promotions`). The server's own error text shows when
  it refuses.
- **Expiring**: the close-to-expiry list by window, with *Mark as seen*.
  On by default; the account menu turns it off on this phone. Hidden when
  the list answers 403 or 404 (no access, or no such feature).
- Every action the user's role can't do is hidden (`GET
  /iam/me/permissions`, the rules of `route_rules.golden`), and so is what
  belongs to a module that is off.
- Texts in English, Dutch and Brazilian Portuguese, following the phone.

The contract with the server (device login, `/mobile/config`) is described in
the device-login pull request and the `iam` OpenAPI spec.

## Layout

| Path | What |
|---|---|
| `shared/src/commonMain` | Logic and screens: `connect` (server address), `auth` (PKCE, device token, access token refresh), `api` (ktor client, models), `home` (needs attention, who may do what, the tabs), `orders`, `products` (the requests the tab sends), `expiring`, `settings` (this phone's own choices), `outbox` (upload queue on disk), `app` (`AppModel`, the app's state), `ui` (Compose screens), `i18n` (texts) |
| `shared/src/commonTest` | Unit tests; they run on the JVM (Android host tests) and on the iOS simulator |
| `shared/src/androidMain` | Keystore secret store, CameraX + ML Kit QR reader, ML Kit document scanner, file picker, Custom Tab |
| `shared/src/iosMain` | Keychain secret store, AVFoundation QR reader, VisionKit scanner, document picker, `ASWebAuthenticationSession`, `MainViewController` |
| `androidApp` | The Android app: `MainActivity` (links), `UploadWorker` (WorkManager sends the outbox, also after the app is closed) |
| `iosApp` | The SwiftUI host (`project.yml` for XcodeGen); the outbox is sent while the app runs and each time it comes to the front |

## Build

GitHub builds the apps in two pipelines of their own, apart from the
CommerceOS one (`ci.yml`, which skips changes that only touch `mobile/`):

- `.github/workflows/android.yml`: runs on changes to `mobile/` outside
  `iosApp/`, and on a release tag only when those changed since the
  previous tag.
- `.github/workflows/ios.yml`: runs on changes to `mobile/` outside
  `androidApp/` and `smokeTest/`, with the same tag rule.

Their jobs:

- **Android** job (Ubuntu): the shared tests, then the debug APK as the
  artifact `commerceos-android-debug`, and the minified release APK with its
  R8 `mapping.txt` as `commerceos-android-release` (signed with the debug key
  except on a tag). Retrace a release crash's stack trace with that mapping.
- **Android smoke test** job: the minified app (the `minified` build type:
  the release build and its R8 rules, with the debug key) on an emulator,
  driven by `smokeTest` with UiAutomator: Connect, the QR scanner, sign-in
  against a fake server, then every tab, the + sheet, an order, a product,
  the barcode camera and the Expiring switch. Any crash fails it; its
  screenshots are the artifact `android-smoke-screenshots`. On a `v*` tag
  the release APK and its mapping are attached to the GitHub release only
  after it passed, as `commerceos-android-<tag>.apk` and
  `commerceos-android-<tag>-mapping.txt`.
- **iOS** job (macOS): the shared tests on the iOS simulator, then an
  unsigned IPA as the artifact `commerceos-ios-unsigned`.

To build on your own computer you need JDK 21 and the Android SDK (platform
37.2); for iOS a Mac with Xcode and XcodeGen.

```sh
cd mobile
./gradlew :shared:testAndroidHostTest        # the shared tests on the JVM
./gradlew :androidApp:assembleDebug          # androidApp/build/outputs/apk/debug/androidApp-debug.apk
./gradlew :smokeTest:connectedCheck          # the smoke test on a connected phone or emulator (minified app)
./gradlew :shared:iosSimulatorArm64Test      # the shared tests on the iOS simulator (Mac)
cd iosApp && xcodegen generate && open iosApp.xcodeproj   # then Run in Xcode (Mac)
```

A release tag's build carries the tag's number: v1.2.3 gives version
1.2.3 and version code 1002003 (Android) or build 1002003 (iOS), so each
release installs over the last one and keeps the app's settings and login.
CI passes it as `ORG_GRADLE_PROJECT_appVersion`; locally use
`./gradlew -PappVersion=v1.2.3 …`. Other builds use `app-version` in
`gradle/libs.versions.toml`; the iOS CI build passes it to xcodebuild and
checks the app's Info.plist (`MARKETING_VERSION` in `iosApp/project.yml`
is only for local Xcode builds). A server whose `min_app_version` is higher asks the
user to update.

## Install on Android

1. Download the APK: from the GitHub release (*Settings › Account › Mobile app* in
   the admin links there), or the `commerceos-android-debug` artifact of a
   workflow run (it is a zip holding the APK).
2. Open it on the phone and allow installing apps from that source when asked.
3. Open CommerceOS and scan the QR code under *Settings › Account › Mobile app*.

The document scanner and the QR reader use Google Play services.

## Install on iPhone with AltStore

The IPA is unsigned; AltStore signs it with your own Apple ID, so no Apple
developer account is needed (with a free Apple ID the app must be refreshed
every 7 days, which AltStore does by itself when AltServer can be reached).

1. Install AltServer on your Mac or Windows PC and AltStore on the iPhone, as
   described on [altstore.io](https://altstore.io).
2. Download the `commerceos-ios-unsigned` artifact of a workflow run and unzip
   it: it holds `CommerceOS-unsigned.ipa`.
3. Get the IPA onto the iPhone (AirDrop, Files or iCloud Drive), open
   AltStore › *My Apps* › **+**, and pick the IPA.
4. On the iPhone, trust your Apple ID under *Settings › General › VPN &
   Device Management* if asked, then open CommerceOS and scan the QR code
   under *Settings › Account › Mobile app* with the app, or with the Camera app.

Sideloadly works the same way with the same IPA.
