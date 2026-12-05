# Privacy Policy — rclone mirror dashboard

This tool runs entirely on the user's machine.

- **No data collection**: the dashboard does not send telemetry, analytics or
  user data to any server.
- **Credentials**: OAuth tokens are stored only in the local
  `~/.config/rclone/rclone.conf` (mode 0600). They are never transmitted to
  third parties and never displayed in the UI or logs.
- **Google API usage**: the app requests the Google Drive scope solely to list
  and copy files between the user's local tree and the user's own Drive, as
  configured by the user. Google user data is not used for advertising,
  profiling, or shared with anyone.
- **Storage**: sizes and configuration are kept in local files under
  `~/.cache` and `~/.config`.
- **Removal**: delete the local files and revoke access at
  <https://myaccount.google.com/permissions>.

Contact: iberi22@gmail.com
