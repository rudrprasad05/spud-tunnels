# OkHttp ships its own consumer rules. Nothing app-specific is reflected on.

# WorkManager's Room database is created by reflection through its no-argument
# constructor. R8 strips it otherwise and the app crashes at launch.
-keep class * extends androidx.room.RoomDatabase { <init>(); }
