import java.util.Properties
import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
  id("com.android.application")
  id("com.google.devtools.ksp")
}

val releaseIdentity = Properties().apply {
  rootProject.file("../../internal/version/version.properties").inputStream().use { load(it) }
}
val micdropVersion = requireNotNull(releaseIdentity.getProperty("version"))
val micdropVersionCode = requireNotNull(releaseIdentity.getProperty("android_version_code")).toInt()
require(micdropVersionCode in 1..2100000000)

android {
  namespace = "com.maskarauder.micdrop"
  compileSdk = 37
  buildToolsVersion = "36.0.0"
  ndkVersion = "27.0.12077973"
  buildFeatures { buildConfig = true }
  androidResources {
    localeFilters += listOf("en", "es", "de", "ja")
  }
  bundle {
    language {
      enableSplit = false
    }
  }

  val emulatorScreenshots = providers.gradleProperty("micdropEmulatorScreenshots").orNull == "true"

  defaultConfig {
    applicationId = "com.maskarauder.micdrop"
    minSdk = 31
    targetSdk = 36
    versionCode = micdropVersionCode
    versionName = micdropVersion
    testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    val revision = System.getenv("GITHUB_SHA")?.takeIf { it.matches(Regex("[0-9a-f]{40}")) }?.take(12) ?: "local"
    buildConfigField("String", "REVISION", "\"$revision\"")
    if (!emulatorScreenshots) {
      ndk { abiFilters += "arm64-v8a" }
    }
  }
  if (emulatorScreenshots) {
    packaging { jniLibs { excludes += "**/*.so" } }
  }
  signingConfigs.getByName("debug") {
    System.getenv("MICDROP_DEBUG_KEYSTORE")?.let { path ->
      val keystore = file(path)
      require(keystore.isFile) { "MICDROP_DEBUG_KEYSTORE must point to an existing keystore" }
      storeFile = keystore
      storePassword = "android"
      keyAlias = "androiddebugkey"
      keyPassword = "android"
    }
  }
  val releaseSigning = System.getenv("MICDROP_RELEASE_SIGNING_PROPS")?.let { path ->
    val propsFile = file(path)
    require(propsFile.isFile) { "MICDROP_RELEASE_SIGNING_PROPS must point to an existing properties file" }
    val props = Properties().apply { propsFile.inputStream().use { load(it) } }
    val keystore = file(requireNotNull(props.getProperty("storeFile")) { "Missing storeFile in release signing properties" })
    require(keystore.isFile) { "Release keystore must point to an existing file" }
    signingConfigs.create("release") {
      storeFile = keystore
      storePassword = requireNotNull(props.getProperty("storePassword")) { "Missing storePassword in release signing properties" }
      keyAlias = requireNotNull(props.getProperty("keyAlias")) { "Missing keyAlias in release signing properties" }
      keyPassword = requireNotNull(props.getProperty("keyPassword")) { "Missing keyPassword in release signing properties" }
    }
  }
  buildTypes {
    debug { applicationIdSuffix = ".dev" }
    release {
      isMinifyEnabled = true
      isShrinkResources = true
      proguardFiles(
        getDefaultProguardFile("proguard-android-optimize.txt"),
        "proguard-rules.pro",
      )
      if (releaseSigning != null) {
        signingConfig = releaseSigning
      }
      ndk { debugSymbolLevel = "SYMBOL_TABLE" }
    }
  }
  compileOptions {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
  }
  sourceSets.getByName("main").assets.srcDir("../../../.deps/webrtc/android/assets")
  sourceSets.getByName("main").assets.srcDir("../../../third_party/qr-assets")
  sourceSets.getByName("main").assets.srcDir("../../shared/setup")
  sourceSets.getByName("main").assets.srcDir("../../../third_party/remote-assets")
  sourceSets.getByName("test").resources.srcDir("../../../internal/identity/testdata")
  sourceSets.getByName("test").resources.srcDir("../../../apps/windows-host/testdata")
}

kotlin {
  compilerOptions {
    jvmTarget.set(JvmTarget.JVM_17)
  }
}

val projectLicenseAssets = layout.buildDirectory.dir("generated/project-license-assets").get().asFile
val syncProjectLicenses = tasks.register<Sync>("syncProjectLicenses") {
  from(rootProject.file("../../LICENSE"), rootProject.file("../../NOTICE"))
  into(projectLicenseAssets)
}
android.sourceSets.getByName("main").assets.directories.add(projectLicenseAssets.absolutePath)
tasks.named("preBuild") { dependsOn(syncProjectLicenses) }

dependencies {
  implementation("org.java-websocket:Java-WebSocket:1.6.1")
  implementation("org.slf4j:slf4j-nop:2.0.20")
  implementation("androidx.activity:activity:1.11.0")
  // Bundled decoder and camera UI: scanning also works without internet/GMS.
  implementation("com.journeyapps:zxing-android-embedded:4.3.0")
  implementation("com.google.zxing:core:3.5.4")
  // Session/UI lifecycle only; the existing native WebRTC engine still owns PCM.
  implementation("androidx.media3:media3-session:1.11.1")
  // Android 16+ AppFunctions (on-device MCP for Gemini and privileged system agents).
  implementation("androidx.appfunctions:appfunctions:1.0.0")
  ksp("androidx.appfunctions:appfunctions-compiler:1.0.0")
  implementation(files("../../../.deps/webrtc/android/libwebrtc.aar"))
  testImplementation("junit:junit:4.13.2")
  androidTestImplementation("androidx.test.ext:junit:1.3.0")
  androidTestImplementation("androidx.test:runner:1.7.0")
}
