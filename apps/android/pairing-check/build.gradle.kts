import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
  id("com.android.application")
}

// Exercise the actual app's pairing and connection code on an x86_64 emulator without
// packaging the arm64-only WebRTC engine. This APK is test-only, never shipped.
val pairingSourcesDir = layout.buildDirectory.dir("generated/pairing").get().asFile
val syncPairingSources = tasks.register<Sync>("syncPairingSources") {
  from("../app/src/main/java") {
    include(listOf("AndroidIdentity", "PublicIdentity", "LanInvitation", "LanNetwork", "LanRecovery", "PairingClient",
      "ConnectionFailure", "ConnectionPreferences", "ConnectionNumberField", "AddressEdit", "SignalingFailure",
      "SignalingRoute", "LocalProbe", "RemoteConnection", "RemoteHttp", "RemoteTunnel", "EngineStream",
      "OfferAttempt", "SessionResume", "PhoneControl", "TrickleIce", "ContinuousIce", "TurnTlsTrust")
      .map { "com/maskarauder/micdrop/$it.kt" })
  }
  into(pairingSourcesDir)
}

android {
  namespace = "com.maskarauder.micdrop.pairingcheck"
  compileSdk = 36
  buildToolsVersion = "36.0.0"
  defaultConfig {
    applicationId = "com.maskarauder.micdrop.pairingcheck"
    minSdk = 31
    targetSdk = 36
    testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
  }
  compileOptions {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
  }
  sourceSets.getByName("main").kotlin.directories.add(pairingSourcesDir.absolutePath)
}

kotlin {
  compilerOptions {
    jvmTarget.set(JvmTarget.JVM_17)
  }
}
tasks.named("preBuild") { dependsOn(syncPairingSources) }

dependencies {
  implementation("org.java-websocket:Java-WebSocket:1.6.1")
  implementation("org.slf4j:slf4j-nop:2.0.20")
  androidTestImplementation("androidx.test.ext:junit:1.3.0")
  androidTestImplementation("androidx.test:runner:1.7.0")
}
