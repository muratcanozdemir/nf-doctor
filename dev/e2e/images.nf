params.image = 'ubuntu:24.04'
process IN_CONTAINER { container params.image; script: 'true' }
workflow { IN_CONTAINER() }
