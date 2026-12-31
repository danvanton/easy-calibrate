EASY CALIBRATE FOR WINDOWS

1. If you are reading this inside the .zip, close it, right-click the .zip and
   choose Extract All. The app does not work from inside the .zip.
2. Open EasyCalibrate.exe.
   Windows may say "Windows protected your PC", because the app is not signed
   yet. If you got it from github.com/danvanton/easy-calibrate, choose
   More info, then Run anyway.
3. A black window opens, then the app opens in your browser. Keep the black
   window open while you calibrate. To stop, press Quit at the bottom of the
   page.

Everything the app needs is in this folder, so keep the files together. There
is nothing else to install, apart from the meter driver below.


THE METER DRIVER (SPYDER METERS, ONCE)

In Setup, under Meter, open "First time with this meter on this computer?" and
press Install the meter driver. Then unplug the meter and plug it back in.

If Test meter still finds no meter, Windows may be using another driver for it:
 - Open Device Manager and find the meter.
 - Right-click it, choose Update driver, Browse my computer, then Let me pick
   from a list, and choose the Argyll one.
To use the maker's own app again, do the same and pick the other driver, or run
tools\argyll\usb\ArgyllCMS_uninstall_USB.exe.

Programs that control keyboard or PC lights (Logitech, Gigabyte RGB Fusion, MSI
Center) are known to get in the way of meters. Close them if readings fail.


THE USB STICK

Format the stick for the pattern files as FAT32 or NTFS. Many TVs can't read
exFAT, which larger sticks often come with, and say the stick is damaged.


TO REMOVE THE APP

Delete this folder. Your sessions are in %AppData%\easy-calibrate.


LICENSE

Easy Calibrate is free software under the GNU AGPL, version 3 or later, and
comes with no warranty. The licenses folder has the full text, and says where
to get the source code.
