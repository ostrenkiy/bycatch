// Films film.html or header.html, one picture for each frame:
//   node film.js film.html OUT 60 22.5      node film.js header.html OUT 24 16
// The clock of the page is stepped, so every run gives the same film. Then, for the film:
//   ffmpeg -framerate 60 -i OUT/%05d.jpg -c:v libx264 -crf 17 -pix_fmt yuv420p film.mp4
// and for the header, whose last second fades into its first, so that it loops:
//   ffmpeg -framerate 24 -i OUT/%05d.jpg -filter_complex "[0]split[a][b];[a]trim=1:16,setpts=PTS-STARTPTS[x];
//     [b]trim=0:1,setpts=PTS-STARTPTS[y];[x][y]xfade=transition=fade:duration=1:offset=14,fps=15,scale=960:-1"
//     -t 15 -c:v libwebp -q:v 30 -compression_level 6 -loop 0 header.webp
// Needs Playwright with Chromium, and the network for the two fonts.
const fs=require('fs'),path=require('path');
(async()=>{
  const [,,page='film.html',out='out',fps=60,seconds=22.5]=process.argv;
  fs.mkdirSync(out,{recursive:true});
  const browser=await require('playwright').chromium.launch(),tab=await browser.newPage();
  await tab.goto('file://'+path.join(__dirname,page));await tab.evaluate('ready');
  for(let f=0;f<fps*seconds;f++){
    const jpeg=await tab.evaluate(`to(${f/fps}),c.toDataURL('image/jpeg',.95)`);
    fs.writeFileSync(path.join(out,String(f).padStart(5,'0')+'.jpg'),Buffer.from(jpeg.split(',')[1],'base64'));
  }
  await browser.close();
})();
