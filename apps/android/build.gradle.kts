buildscript {
  repositories {
    google()
    mavenCentral()
  }
  dependencies {
    // Override AGP 9.5's default built-in KGP (2.2.10) to track Kotlin 2.5.0.
    classpath("org.jetbrains.kotlin:kotlin-gradle-plugin:2.5.0")
  }
}

plugins {
  id("com.android.application") version "9.5.3" apply false
  id("com.google.devtools.ksp") version "2.3.16" apply false
}
