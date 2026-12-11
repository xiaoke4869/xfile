export type DiskLocation={name:string;path:string;diskImage?:boolean}
export type DiskDetails=DiskLocation&{capacityKnown:boolean;totalBytes:number;freeBytes:number}
export type DiskState={status:'loading'|'ready'|'error';data?:DiskDetails}

export function diskCapacity(data?:DiskDetails){
 return !!data?.capacityKnown&&Number.isFinite(data.totalBytes)&&Number.isFinite(data.freeBytes)&&data.totalBytes>0&&data.freeBytes>=0&&data.freeBytes<=data.totalBytes
}
export function diskSize(bytes:number){
 const units=['B','KiB','MiB','GiB','TiB','PiB'];let unit=0
 while(bytes>=1024&&unit<units.length-1){bytes/=1024;unit++}
 return `${new Intl.NumberFormat('zh-CN',{maximumFractionDigits:1}).format(bytes)} ${units[unit]}`
}
