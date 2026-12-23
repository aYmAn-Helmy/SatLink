import * as PE from 'pe-library';
import * as RE from 'resedit';
import fs from 'fs'
import {Resvg} from '@resvg/resvg-js'
const svg=fs.readFileSync('../desktop/ui/mark.svg')
const sizes=[16,24,32,48,64,128,256]
const images=sizes.map(w=>Buffer.from(new Resvg(svg,{fitTo:{mode:'width',value:w}}).render().asPng()))
const header=Buffer.alloc(6+sizes.length*16)
header.writeUInt16LE(1,2);header.writeUInt16LE(images.length,4)
let offset=header.length
images.forEach((im,i)=>{
 let pos=6+i*16;header[pos]=header[pos+1]=sizes[i]&255;header.writeUInt16LE(1,pos+4);header.writeUInt16LE(32,pos+6);header.writeUInt32LE(im.length,pos+8);header.writeUInt32LE(offset,pos+12);offset+=im.length
})
const ico=Buffer.concat([header,...images])
fs.writeFileSync('../dist/mark.ico',ico)
const data=fs.readFileSync('../dist/program.exe')
const exe=PE.NtExecutable.from(data)
const res=PE.NtExecutableResource.from(exe)
const iconFile=RE.Data.IconFile.from(ico)
RE.Resource.IconGroupEntry.replaceIconsForResource(res.entries,101,1033,iconFile.icons.map(i=>i.data))
const vi=RE.Resource.VersionInfo.create(1033,{fileType:1,fileOS:0x40004,fileFlagsMask:0x3f,fileFlags:0},[])
vi.setFileVersion(1,1,0,0,1033);vi.setProductVersion(1,1,0,0,1033)
vi.setStringValues({lang:1033,codepage:1200},{ProductName:'SatLink Desktop',FileDescription:'SatLink Desktop · Satellite receiver player',InternalName:'SatLink-Desktop',OriginalFilename:'SatLink-Desktop.exe',Comments:'Independent companion for compatible home network receivers.'})
vi.outputToResourceEntries(res.entries)
res.outputResource(exe)
const result=Buffer.from(exe.generate())
fs.writeFileSync('../dist/SatLink-Desktop.exe',result)
const check=PE.NtExecutableResource.from(PE.NtExecutable.from(result))
console.log('Executable',result.length,'bytes',check.entries.map(e=>e.type))
