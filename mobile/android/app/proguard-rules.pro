# Domus Android release keep rules.
# Minification is currently disabled (isMinifyEnabled=false) until a release
# build can be verified on device; this file exists so enabling it does not
# break the build, and keeps the reflection/serialization surfaces that
# R8 would otherwise strip or rename.
-keepattributes Signature, InnerClasses, EnclosingMethod
-keepattributes *Annotation*
# Kotlin serialization / reflection metadata
-keep class kotlinx.serialization.** { *; }
-keepclassmembers class ** {
    @kotlinx.serialization.Serializable *;
}
# Data models exchanged with the hub API (JSON field names are the contract)
-keep class com.domus.app.data.** { *; }
-keep class com.domus.app.domain.** { *; }
