EASY CALIBRATE FOR LINUX AND RASPBERRY PI

1. Open a terminal in this folder and run:   ./easycal
2. The app opens in your browser. To stop, press Quit at the bottom of the
   page, or Ctrl+C in the terminal.

On a Pi without a screen, run this and open the address it prints on your phone:
   ./easycal -lan -no-browser

Everything the app needs is in this folder, so keep the files together.


LETTING THE APP USE THE METER (ONCE)

Many desktop systems already allow it. If Test meter finds no meter, run this
once, then unplug the meter and plug it back in:

   sudo groupadd -f colord
   sudo usermod -aG colord "$USER"
   sudo cp tools/argyll/usb/55-Argyll.rules /etc/udev/rules.d/
   sudo udevadm control --reload

Then log out and back in.


THE USB STICK

Format the stick for the pattern files as FAT32 or NTFS. Many TVs can't read
exFAT, which larger sticks often come with, and say the stick is damaged.


TO REMOVE THE APP

Delete this folder. Your sessions are in ~/.config/easy-calibrate.


LICENSE

Easy Calibrate is free software under the GNU AGPL, version 3 or later, and
comes with no warranty. The licenses folder has the full text, and says where
to get the source code.
