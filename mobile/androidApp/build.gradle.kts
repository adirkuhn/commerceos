plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
}

// The release tag's number on a tag build (CI sets
// ORG_GRADLE_PROJECT_appVersion=v1.2.3), else the version catalog's. The
// version code grows with every release: 1.2.3 -> 1_002_003, so a new APK
// installs over the old one and keeps its data.
val appVersion: String = providers.gradleProperty("appVersion").orNull
    ?.removePrefix("v")?.takeIf { it.isNotBlank() }
    ?: libs.versions.app.version.get()
val appVersionCode: Int = Regex("""(\d+)\.(\d+)\.(\d+)""").matchEntire(appVersion)
    ?.destructured?.let { (major, minor, patch) ->
        require(minor.toInt() < 1000 && patch.toInt() < 1000) { "appVersion $appVersion: minor and patch must be below 1000" }
        major.toInt() * 1_000_000 + minor.toInt() * 1_000 + patch.toInt()
    } ?: error("appVersion must look like 1.2.3, got $appVersion")

android {
    namespace = "com.commerceos.mobile.android"
    // Compose 1.13 needs 37.1 or later.
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        applicationId = "com.commerceos.mobile"
        minSdk = 26
        targetSdk = 36
        versionCode = appVersionCode
        versionName = appVersion
    }

    // The release key comes from CI secrets (see .github/workflows/android.yml).
    // Without them (local builds) the release APK falls back to the debug key.
    val releaseKeystore = System.getenv("ANDROID_KEYSTORE_PATH")?.let(::file)?.takeIf { it.exists() }
    signingConfigs {
        if (releaseKeystore != null) {
            create("release") {
                storeFile = releaseKeystore
                storeType = "pkcs12"
                storePassword = System.getenv("ANDROID_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("ANDROID_KEY_ALIAS")
                keyPassword = System.getenv("ANDROID_KEYSTORE_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = signingConfigs.findByName("release") ?: signingConfigs.getByName("debug")
        }
        // The release build (same R8 rules) with the debug key, for the smoke
        // test in :smokeTest, which drives it on an emulator.
        create("minified") {
            initWith(getByName("release"))
            signingConfig = signingConfigs.getByName("debug")
            matchingFallbacks += listOf("release")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_21
        targetCompatibility = JavaVersion.VERSION_21
    }
    buildFeatures { compose = true }
}

kotlin { jvmToolchain(21) }

dependencies {
    implementation(project(":shared"))
    implementation(libs.activity.compose)
    implementation(libs.work)
}
