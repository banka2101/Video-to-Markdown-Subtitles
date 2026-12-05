"""Build the application icon from the same vector geometry as the UI mark."""
from pathlib import Path
from PIL import Image, ImageDraw
import struct

root = Path(__file__).resolve().parent
image = Image.new("RGBA", (1024, 1024))
draw = ImageDraw.Draw(image)
draw.rounded_rectangle((16, 16, 1008, 1008), radius=330, fill="#5938A7")
for x, height in zip((268, 390, 512, 634, 756), (200, 420, 620, 340, 180)):
    draw.rounded_rectangle((x-36, 512-height//2, x+36, 512+height//2), radius=36, fill="white")
image.save(root / "web" / "app.ico", sizes=[(16,16),(24,24),(32,32),(48,48),(64,64),(128,128),(256,256)])

# Emit a small AMD64 COFF resource object, keeping icon builds independent of SDK tools.
ico = (root / "web" / "app.ico").read_bytes()
count = struct.unpack_from("<H", ico, 4)[0]
icons = []
group = bytearray(struct.pack("<HHH", 0, 1, count))
for n in range(count):
    entry = ico[6+n*16:22+n*16]
    length, offset = struct.unpack_from("<II", entry, 8)
    icons.append(ico[offset:offset+length])
    group += entry[:12] + struct.pack("<H", n+1)
resource = bytearray()
def allocate(size):
    offset = len(resource)
    resource.extend(bytes(size))
    return offset
def directory(entries):
    offset = allocate(16+8*len(entries))
    struct.pack_into("<HH", resource, offset+12, 0, len(entries))
    for n, (identifier, target) in enumerate(entries):
        struct.pack_into("<II", resource, offset+16+n*8, identifier, target)
    return offset
root_offset = directory([(3,0),(14,0)])
icon_directory = directory([(n+1,0) for n in range(count)])
group_directory = directory([(1,0)])
struct.pack_into("<I",resource,20,icon_directory|0x80000000)
struct.pack_into("<I",resource,28,group_directory|0x80000000)
leaves = []
for type_directory, index, payload in [(icon_directory,n,data) for n,data in enumerate(icons)] + [(group_directory,0,bytes(group))]:
    language = directory([(0x409,0)])
    data_entry = allocate(16)
    struct.pack_into("<I",resource,type_directory+20+index*8,language|0x80000000)
    struct.pack_into("<I",resource,language+20,data_entry)
    leaves.append((data_entry,payload))
relocations = bytearray()
for data_entry, payload in leaves:
    resource.extend(bytes((-len(resource))%4))
    data_offset = allocate(len(payload))
    resource[data_offset:data_offset+len(payload)] = payload
    struct.pack_into("<IIII",resource,data_entry,data_offset,len(payload),0,0)
    relocations += struct.pack("<IIH",data_entry,0,3) # IMAGE_REL_AMD64_ADDR32NB
raw_pointer = 20+40
relocation_pointer = raw_pointer+len(resource)
symbol_pointer = relocation_pointer+len(relocations)
header = struct.pack("<HHIIIHH",0x8664,1,0,symbol_pointer,1,0,0)
section = struct.pack("<8sIIIIIIHHI",b".rsrc\0\0\0",0,0,len(resource),raw_pointer,relocation_pointer,0,len(leaves),0,0x40000040)
symbol = struct.pack("<8sIhHBB",b".rsrc\0\0\0",0,1,0,3,0)
(root / "app_windows_amd64.syso").write_bytes(header+section+resource+relocations+symbol+struct.pack("<I",4))
