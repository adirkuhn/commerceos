// The app's smoke test on a phone or emulator, against the minified app (R8
// with the release rules): it drives the installed app with UiAutomator from
// its own process, as a user would, and fails on any crash. CI runs it on an
// emulator (.github/workflows/android.yml):
//   ./gradlew :smokeTest:connectedCheck
plugins {
    alias(libs.plugins.android.test)
}

android {
    namespace = "com.commerceos.mobile.smoke"
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        minSdk = 26
        targetSdk = 36
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    buildTypes {
        // Matches the app's minified build type: the release build with the debug key.
        create("minified") {
            isDebuggable = true
            signingConfig = signingConfigs.getByName("debug")
            matchingFallbacks += listOf("release")
        }
    }

    targetProjectPath = ":androidApp"
    // The test runs in its own process, so the app under test stays exactly as R8 left it.
    experimentalProperties["android.experimental.self-instrumenting"] = true

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_21
        targetCompatibility = JavaVersion.VERSION_21
    }
}

kotlin { jvmToolchain(21) }

androidComponents {
    beforeVariants(selector().all()) { it.enable = it.buildType == "minified" }
}

dependencies {
    implementation(libs.test.junit)
    implementation(libs.test.runner)
    implementation(libs.test.uiautomator)
    implementation(libs.mockwebserver)
}
